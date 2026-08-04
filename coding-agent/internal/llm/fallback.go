package llm

import (
	"context"
	"fmt"
	"strings"
)

// FallbackClient tries the primary client and, on billing/auth errors, retries
// with the secondary client. This lets Friday work even when Claude credits run out.
type FallbackClient struct {
	primary   Client
	secondary Client
	primaryName   string
	secondaryName string
}

// NewFallbackClient wraps two clients. primary is tried first; secondary is used
// when primary returns a credit / auth / quota error.
func NewFallbackClient(primary Client, primaryName string, secondary Client, secondaryName string) *FallbackClient {
	return &FallbackClient{
		primary:       primary,
		secondary:     secondary,
		primaryName:   primaryName,
		secondaryName: secondaryName,
	}
}

func (f *FallbackClient) Complete(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	resp, err := f.primary.Complete(ctx, req)
	if err != nil && isFallbackError(err) {
		fmt.Printf("⚠️  %s unavailable (%s), falling back to %s\n", f.primaryName, shortErr(err), f.secondaryName)
		return f.secondary.Complete(ctx, req)
	}
	return resp, err
}

func (f *FallbackClient) CompleteWithTools(ctx context.Context, req *CompletionRequest) (*CompletionResponse, error) {
	resp, err := f.primary.CompleteWithTools(ctx, req)
	if err != nil && isFallbackError(err) {
		fmt.Printf("⚠️  %s unavailable (%s), falling back to %s\n", f.primaryName, shortErr(err), f.secondaryName)
		return f.secondary.CompleteWithTools(ctx, req)
	}
	return resp, err
}

// isFallbackError returns true for errors that are worth retrying on a different provider
// (credit exhaustion, invalid API key, rate limit, service unavailable).
func isFallbackError(err error) bool {
	msg := strings.ToLower(err.Error())
	triggers := []string{
		"credit balance",
		"too low",
		"insufficient",
		"billing",
		"invalid x-api-key",
		"authentication",
		"unauthorized",
		"rate limit",
		"quota",
		"overloaded",
		"service unavailable",
		"529",
		"401",
		"402",
		"429",
	}
	for _, t := range triggers {
		if strings.Contains(msg, t) {
			return true
		}
	}
	return false
}

func shortErr(err error) string {
	msg := err.Error()
	if len(msg) > 60 {
		return msg[:60] + "..."
	}
	return msg
}
