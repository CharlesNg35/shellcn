package eino

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/cloudwego/eino-ext/components/model/openai"
	goopenai "github.com/meguminnnnnnnnn/go-openai"
	"google.golang.org/genai"

	"github.com/charlesng35/shellcn/internal/ai/engine"
)

const upstreamMessageLimit = 160

var statusInText = regexp.MustCompile(`status code: (\d{3})`)

var errEmptyResponse = errors.New("the provider ended its answer without any content")

// errorEvent turns a provider failure into an error event whose text tells the
// user what to do; the SDK's own wording, which can echo request URLs and
// bodies, travels only in Detail for the server log.
func errorEvent(err error) engine.StreamEvent {
	return engine.StreamEvent{Type: engine.EventError, Err: describeProviderError(err), Detail: err.Error()}
}

func describeProviderError(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "The answer was stopped."
	case errors.Is(err, context.DeadlineExceeded):
		return "The provider did not respond in time. Try again."
	case errors.Is(err, errEmptyResponse):
		return "The provider returned an empty answer. Try again."
	}
	if status, upstream := providerStatus(err); status != 0 {
		return describeStatus(status, upstream)
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "The provider did not respond in time. Try again."
	}
	var opErr *net.OpError
	var dnsErr *net.DNSError
	if errors.As(err, &opErr) || errors.As(err, &dnsErr) {
		return "Could not reach the provider. Check its base URL and the network."
	}
	return "The provider failed to answer. Try again, or check the provider settings."
}

func describeStatus(status int, upstream string) string {
	suffix := ""
	if upstream != "" {
		suffix = " (" + upstream + ")"
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return "The provider rejected the API key. Check the key in the provider settings."
	case status == http.StatusNotFound:
		return "Model not found. Check the model name in the provider settings."
	case status == http.StatusTooManyRequests:
		return "Rate limited by the provider. Try again shortly."
	case status == http.StatusRequestEntityTooLarge:
		return "The conversation is too long for this model. Start a new conversation."
	case status >= 500:
		return "The provider is unavailable" + suffix + ". Try again later."
	default:
		return "The provider rejected the request" + suffix + "."
	}
}

// providerStatus finds the HTTP status and the provider's own short message
// in any of the SDK errors the adapters can return.
func providerStatus(err error) (int, string) {
	var oa *openai.APIError
	if errors.As(err, &oa) && oa.HTTPStatusCode > 0 {
		return oa.HTTPStatusCode, sanitize(oa.Message)
	}
	var or *goopenai.RequestError
	if errors.As(err, &or) && or.HTTPStatusCode > 0 {
		return or.HTTPStatusCode, sanitize(bodyMessage(string(or.Body)))
	}
	var an *anthropic.Error
	if errors.As(err, &an) && an.StatusCode > 0 {
		return an.StatusCode, sanitize(bodyMessage(an.RawJSON()))
	}
	var ge genai.APIError
	if errors.As(err, &ge) && ge.Code > 0 {
		return ge.Code, sanitize(ge.Message)
	}
	var gp *genai.APIError
	if errors.As(err, &gp) && gp.Code > 0 {
		return gp.Code, sanitize(gp.Message)
	}
	if m := statusInText.FindStringSubmatch(err.Error()); m != nil {
		status, _ := strconv.Atoi(m[1])
		return status, ""
	}
	return 0, ""
}

// bodyMessage extracts error.message from a JSON error body. Any other body
// (a proxy's HTML or plain-text page) is dropped: it can name internal hosts.
func bodyMessage(body string) string {
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, "{") {
		return ""
	}
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(body), &parsed) != nil {
		return ""
	}
	if parsed.Error.Message != "" {
		return parsed.Error.Message
	}
	return parsed.Message
}

var (
	urlInText  = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`)
	hostInText = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b`)
	markup     = regexp.MustCompile(`<[^>]*>`)
)

// sanitize keeps a provider's own short error message, unless it carries a
// URL, an address or markup: those belong in the server log only, and a
// message with them cut out no longer reads.
func sanitize(s string) string {
	if markup.MatchString(s) || urlInText.MatchString(s) || hostInText.MatchString(s) {
		return ""
	}
	return clip(s)
}

func clip(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= upstreamMessageLimit {
		return s
	}
	return string([]rune(s)[:upstreamMessageLimit]) + "…"
}
