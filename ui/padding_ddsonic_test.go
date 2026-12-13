package ui

import "testing"

// ddsonic (#302): padding_horizontal and padding_vertical are retired, and
// nothing in the player sets the padding: the frame has its 3-column, 1-row
// default.
func TestFramePaddingDefault(t *testing.T) {
	top, right, bottom, left := FrameStyle.GetPadding()
	if PaddingH != 3 || VerticalPadding() != 1 || [4]int{top, right, bottom, left} != [4]int{1, 3, 1, 3} {
		t.Fatalf("padding = %d columns, %d rows, frame %d %d %d %d; want 3, 1, frame 1 3 1 3", PaddingH, VerticalPadding(), top, right, bottom, left)
	}
	if PanelWidth != 80-2*3 {
		t.Fatalf("PanelWidth = %d, want %d", PanelWidth, 80-2*3)
	}
}
