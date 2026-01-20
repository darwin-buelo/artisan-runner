//go:build !windows
// +build !windows

package ui

import (
	"errors"

	"lumaprints/shipnitro/tools/artisan-runner/internal/app"
	"lumaprints/shipnitro/tools/artisan-runner/internal/store"
)

func Run(_ *app.Manager, _ *store.Store) error {
	return errors.New("native desktop UI is currently implemented for Windows only")
}
