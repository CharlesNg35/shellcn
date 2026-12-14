package plugin

import "context"

// NoChannels is embedded in a Session that opens no channels: OpenChannel
// returns ErrNotSupported.
type NoChannels struct{}

func (NoChannels) OpenChannel(context.Context, ChannelRequest) (Channel, error) {
	return nil, ErrNotSupported
}
