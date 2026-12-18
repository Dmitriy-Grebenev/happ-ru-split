//go:build windows

package windows

import (
	"context"
	"errors"

	"example.com/happ-ru-split/internal/cidrs"
	"example.com/happ-ru-split/internal/sys"
)

type Status struct {
	Active  bool
	Gateway string
	Device  string
}

type Backend struct{}

func New() *Backend { return &Backend{} }

func (b *Backend) Apply(ctx context.Context, list *cidrs.List, up sys.Uplink) error {
	return errors.New("windows backend is not implemented yet")
}

func (b *Backend) Cleanup(ctx context.Context) error { return nil }

func (b *Backend) Status(ctx context.Context) bool { return false }

func StatusOf(ctx context.Context) Status { return Status{} }
