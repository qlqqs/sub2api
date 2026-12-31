package service

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
)

const AutoReloginMaxRetries = oauthimport.MaxAuthorizationRetries

func AutoReloginRetryDelay(reason string, httpStatus, retries int) time.Duration {
	return oauthimport.AuthorizationRetryDelay(reason, httpStatus, retries)
}

func autoReloginStartDelay() time.Duration { return time.Duration(2+rand.IntN(7)) * time.Second }

func waitAutoRelogin(ctx context.Context, delay time.Duration) error {
	return oauthimport.WaitDelay(ctx, delay)
}
