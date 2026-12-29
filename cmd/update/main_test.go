package main

import (
	"testing"

	"wpm-migration/pkg/store"
)

func TestKeepsType(t *testing.T) {
	for _, tt := range []struct {
		wasTheme, wasPlugin bool
		want                store.PackageType
	}{
		{true, false, store.Theme},
		{false, true, store.Plugin},
		{false, false, ""},
		{true, true, ""},
	} {
		if got := keepsType(tt.wasTheme, tt.wasPlugin); got != tt.want {
			t.Errorf("keepsType(%v, %v) = %q, want %q", tt.wasTheme, tt.wasPlugin, got, tt.want)
		}
	}
}
