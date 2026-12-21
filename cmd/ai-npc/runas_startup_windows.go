//go:build windows

package main

import (
	"context"

	"github.com/SeaMiCloud/ai-npc/config"
)

func runRunAsUserStartupChecks(_ context.Context, _ *config.Config) error {
	return nil
}
