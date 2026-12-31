package oauthimport

import (
	"context"
	"math/rand/v2"
	"time"
)

const MaxAuthorizationRetries = 2

// The import queue and automatic relogin share one temporary-failure policy.
// Verification failures and ambiguous token/save outcomes require review.
func AuthorizationRetryDelay(reason string, httpStatus, retries int) time.Duration {
	if retries < 0 || retries >= MaxAuthorizationRetries {
		return 0
	}
	switch reason {
	case "proxy_connection_failed", "auth_navigation_timeout", "auth_navigation_failed", "browser_launch_failed", "timeout":
	case "auth_http_error":
		if httpStatus != 408 && httpStatus != 429 && (httpStatus < 500 || httpStatus > 599) {
			return 0
		}
	default:
		return 0
	}
	return time.Duration(10+rand.IntN(21)) * time.Second
}

func WaitDelay(ctx context.Context, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

// A binding contains only identity and fingerprints, never passwords or grants.
// It lives for one input row and is not stored in public job snapshots.
type AttemptBinding struct {
	Bound                  bool
	ProxyFingerprint       string
	AccountID              int64
	CredentialsFingerprint string
	WorkspaceID            string
	WorkspaceType          string
}

func importRetryDelay(result Result, retries int) time.Duration {
	if result.State != "failed" || result.AccountID != 0 || result.Action != "" || result.Verification != "" {
		return 0
	}
	return AuthorizationRetryDelay(result.Reason, result.HTTPStatus, retries)
}
