package tray

import (
	"bytes"
	"strings"
	"testing"
)

func TestStatusTooltip(t *testing.T) {
	tests := []struct {
		name   string
		status Status
		want   []string
	}{
		{name: "checking", status: Status{Level: "checking"}, want: []string{"Constatra", "CHECKING"}},
		{name: "offline", status: Status{Level: "offline", LossPct: 100}, want: []string{"OFFLINE", "100% probe loss"}},
		{name: "excellent", status: Status{Level: "excellent", P90LatencyMS: 58.2, LossPct: 1.25}, want: []string{"EXCELLENT", "58 ms p90", "1.2% probe loss"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tooltip := statusTooltip(test.status)
			for _, expected := range test.want {
				if !strings.Contains(tooltip, expected) {
					t.Fatalf("tooltip %q does not contain %q", tooltip, expected)
				}
			}
		})
	}
}

func TestEachQualityLevelRendersDistinctIcon(t *testing.T) {
	levels := []string{"checking", "excellent", "good", "poor", "critical", "offline"}
	rendered := make(map[string]iconBitmap, len(levels))
	for _, level := range levels {
		bitmap := renderStatusIcon(level)
		if len(bitmap.andMask) != iconSize*iconSize/8 {
			t.Fatalf("%s AND mask size = %d", level, len(bitmap.andMask))
		}
		if len(bitmap.xorBits) != iconSize*iconSize*4 {
			t.Fatalf("%s XOR bitmap size = %d", level, len(bitmap.xorBits))
		}
		rendered[level] = bitmap
	}

	for leftIndex, left := range levels {
		for _, right := range levels[leftIndex+1:] {
			if bytes.Equal(rendered[left].xorBits, rendered[right].xorBits) {
				t.Fatalf("%s and %s rendered identical icons", left, right)
			}
		}
	}
}

func TestUnknownStatusFallsBackToChecking(t *testing.T) {
	unknown := renderStatusIcon("unexpected")
	checking := renderStatusIcon("checking")
	if !bytes.Equal(unknown.andMask, checking.andMask) || !bytes.Equal(unknown.xorBits, checking.xorBits) {
		t.Fatal("unknown status did not render as checking")
	}
}
