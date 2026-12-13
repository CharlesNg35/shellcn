package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/transport"
)

func TestEnrollmentRejectionClassification(t *testing.T) {
	if !isEnrollmentRejection(service.ErrEnrollmentInvalid) {
		t.Fatal("invalid enrollment must be a permanent rejection")
	}
	if isEnrollmentRejection(service.ErrNoAgentSupport) {
		t.Fatal("gateway configuration errors must be retryable")
	}
	if isEnrollmentRejection(errors.New("store unavailable")) {
		t.Fatal("gateway failures must be retryable")
	}
}

func TestAgentLossReadsTheSameOnStreamsAsOnRequests(t *testing.T) {
	err := fmt.Errorf("%w: %w", transport.ErrAgentUnavailable, errors.New("session shutdown"))
	want := "the agent for this connection is offline"
	if _, got, _ := streamEndStatus(err, false, "ref"); got != want {
		t.Errorf("stream close reason = %q, want %q", got, want)
	}
	if got := userMessage(err); got != want {
		t.Errorf("request error = %q, want %q", got, want)
	}
}
