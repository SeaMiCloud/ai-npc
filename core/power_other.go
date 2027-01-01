//go:build !windows && !linux && !darwin

package core

import (
	"context"
	"os"
)

func platformActions(context.Context) []string { return nil }
func platformPower(string) error               { return os.ErrInvalid }
