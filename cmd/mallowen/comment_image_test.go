//go:build darwin || windows || linux

package main

import (
	"strings"
	"testing"
)

func TestBlockImagesSplitsMixedParagraphs(t *testing.T) {
	got := blockImages("接到安排：![粘贴的图片](mallowen://attachment/a)转发给同事。")
	if !strings.Contains(got, "接到安排：\n\n![粘贴的图片](mallowen://attachment/a)\n\n转发给同事。") {
		t.Fatalf("mixed paragraph = %q", got)
	}

	alone := "![a](mallowen://attachment/a)"
	if got := blockImages(alone); got != alone {
		t.Fatalf("image alone changed: %q", got)
	}

	code := "\x60\x60\x60\n![a](mallowen://attachment/a)\n\x60\x60\x60"
	if got := blockImages(code); got != code {
		t.Fatalf("code block changed: %q", got)
	}

	got = blockImages("left ![a](mallowen://attachment/a) mid ![b](mallowen://attachment/b) right")
	if strings.Count(got, "\n\n![a]") != 1 || strings.Count(got, "\n\n![b]") != 1 {
		t.Fatalf("two images = %q", got)
	}
}
