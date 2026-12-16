package screens

import "testing"

func TestPageNav_UpOntoTallItem_BottomAligns(t *testing.T) {
	// 10-line pane, 15-line post, two 2-line replies; viewport shows post
	// lines 9-14 with reply 0 selected.
	idx, off := pageNav(-1, 10, 15, []int{15, 17}, []int{2, 2}, 0, 9)
	if idx != -1 || off != 5 {
		t.Errorf("pageNav = (%d, %d), want (-1, 5): post's bottom aligned to the viewport bottom", idx, off)
	}

	idx, off = pageNav(-1, 10, 15, []int{15, 17}, []int{2, 2}, -1, off)
	if idx != -1 || off != 4 {
		t.Errorf("next up = (%d, %d), want (-1, 4): one line at a time within the post", idx, off)
	}
}
