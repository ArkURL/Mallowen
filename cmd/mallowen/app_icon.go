//go:build darwin || windows || linux

package main

import (
	"sync"

	"github.com/egoist/mygo/ui"

	"github.com/arkurl/Mallowen/resources"
)

var (
	appIconOnce   sync.Once
	appIconBitmap *ui.Bitmap
)

// appIcon returns the bundled application icon, decoded once.
func appIcon() *ui.Bitmap {
	appIconOnce.Do(func() {
		bm, err := ui.DecodeBitmap(resources.IconPNG)
		if err == nil {
			appIconBitmap = bm
		}
	})
	return appIconBitmap
}
