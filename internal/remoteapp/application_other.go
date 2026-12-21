//go:build !windows

package remoteapp

import (
	"context"
	"errors"
)

func Launch([]string) error {
	return errors.New("The bundled remote launcher requires Windows")
}

func Access([]string) error {
	return errors.New("The bundled remote launcher requires Windows")
}

func ApplyUpdate([]string) error {
	return errors.New("Remote launcher updates require Windows")
}

func (Desktop) Status(context.Context, string, string, bool) (Status, error) {
	return Status{}, errors.New("Automatic desktop startup requires Windows")
}
