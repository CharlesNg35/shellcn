package redis

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	allChannels         = "*"
	pubsubPayloadLimit  = 4096
	pubsubPatternsLimit = 200
)

// pubsubQueueLimit bounds the messages waiting for a slow viewer; the
// subscription is always read so Redis never buffers output for us.
var pubsubQueueLimit = 10000

func pubsubRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "redis.pubsub.subscribe", Method: plugin.MethodWS, Path: "/pubsub/subscribe", Permission: "redis.pubsub.subscribe", Risk: plugin.RiskSafe, AuditEvent: "redis.pubsub.subscribe", Stream: subscribeStream},
		{ID: "redis.pubsub.patterns", Method: plugin.MethodGet, Path: "/pubsub/patterns", Permission: "redis.pubsub.read", Risk: plugin.RiskSafe, AuditEvent: "redis.pubsub.patterns", Handle: listPubsubPatterns},
	}
}

func subscribePanel() plugin.Panel {
	return plugin.Panel{
		Key: "subscribe", Label: "Subscribe", Icon: plugin.Lucide("radio"), Type: plugin.PanelLogStream,
		Source: &plugin.DataSource{RouteID: "redis.pubsub.subscribe", Method: plugin.MethodWS, Params: map[string]string{"channel": allChannels}},
		Config: plugin.LogStreamConfig{Controls: []plugin.StreamControl{{
			Param: "channel", Label: "Channel",
			OptionsSource: &plugin.DataSource{RouteID: "redis.pubsub.patterns"},
		}}},
	}
}

// listPubsubPatterns offers every channel with subscribers, a pattern per
// channel namespace and all channels.
func listPubsubPatterns(rc *plugin.RequestContext) (any, error) {
	s, err := redisSession(rc)
	if err != nil {
		return nil, err
	}
	ctx, cancel := commandContext(rc.Ctx, s)
	defer cancel()
	channels, err := s.client.PubSubChannels(ctx, "*").Result()
	if err != nil {
		return nil, redisErr(err)
	}
	sort.Strings(channels)
	if len(channels) > pubsubPatternsLimit {
		channels = channels[:pubsubPatternsLimit]
	}
	type option struct {
		Value string `json:"value"`
		Label string `json:"label"`
	}
	items := []option{{Value: allChannels, Label: "All channels"}}
	seen := map[string]bool{allChannels: true}
	add := func(value, label string) {
		if !seen[value] {
			seen[value] = true
			items = append(items, option{Value: value, Label: label})
		}
	}
	for _, channel := range channels {
		if head, _, ok := strings.Cut(channel, ":"); ok && head != "" {
			add(head+":*", head+":*")
		}
	}
	for _, channel := range channels {
		add(channel, channel)
	}
	return plugin.Page[option]{Items: items}, nil
}

// subscribeStream shows the messages published on a channel or pattern as
// log lines. A dedicated connection carries the subscription and closes with
// the stream.
func subscribeStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := redisSession(rc)
	if err != nil {
		return err
	}
	channel := rc.Param("channel")
	if channel == "" {
		channel = allChannels
	}
	if strings.ContainsAny(channel, "\r\n\x00") {
		return fmt.Errorf("%w: invalid channel", plugin.ErrInvalidInput)
	}
	ctx := client.Context()
	var ps *redisclient.PubSub
	if strings.ContainsAny(channel, "*?[") {
		ps = s.client.PSubscribe(ctx, channel)
	} else {
		ps = s.client.Subscribe(ctx, channel)
	}
	defer func() { _ = ps.Close() }()
	if _, err := ps.Receive(ctx); err != nil {
		return redisErr(err)
	}
	queue := newMonitorQueue(pubsubQueueLimit)
	messages := ps.Channel(redisclient.WithChannelSize(256))
	feed := plugin.GoErr("redis pubsub feed", func() error {
		for msg := range messages {
			queue.push(monitorLine(time.Now(), formatPubsub(msg)))
		}
		return nil
	})
	if err := writeMonitorLines(client, []string{monitorLine(time.Now(), "Subscribed to "+subscriptionLabel(channel)+". Messages published from now on appear here.")}, 0); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-feed:
			if err != nil {
				return err
			}
			feed = nil
		case <-queue.ready:
			lines, dropped := queue.take()
			if err := writeMonitorLines(client, lines, dropped); err != nil {
				if ctx.Err() != nil || errors.Is(err, io.ErrClosedPipe) {
					return nil
				}
				return err
			}
		}
	}
}

func subscriptionLabel(channel string) string {
	if channel == allChannels {
		return "all channels"
	}
	return fmt.Sprintf("%q", channel)
}

// formatPubsub is pubsubLine; a test swaps it to break the feed.
var formatPubsub = pubsubLine

func pubsubLine(msg *redisclient.Message) string {
	payload := msg.Payload
	if !utf8.ValidString(payload) {
		payload = escapeBinary(payload)
	}
	if len(payload) > pubsubPayloadLimit {
		payload = strings.ToValidUTF8(payload[:pubsubPayloadLimit], "") + fmt.Sprintf("… (%d bytes)", len(msg.Payload))
	}
	channel := msg.Channel
	if !utf8.ValidString(channel) {
		channel = escapeBinary(channel)
	}
	return channel + " " + payload
}
