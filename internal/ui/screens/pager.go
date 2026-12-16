package screens

// pageNav computes the new replyIndex and scrollOffset after a single j/k
// keypress in a paged item list (PostDetail, cIRC and C-Mail browsing).
//
// Pager behaviour: scroll one line at a time within the current item; only advance
// to the next item once the current item's trailing edge becomes visible (delta>0),
// or retreat once the leading edge becomes visible (delta<0).
//
//   - replyStarts[i] is the start line of reply i within the full content.
//   - replyHeights[i] is the rendered height of reply i.
//   - replyIndex == -1 means the post itself is selected; 0+ indexes into the reply slice.
func pageNav(delta, paneH, postH int, replyStarts, replyHeights []int, replyIndex, scrollOffset int) (newReplyIndex, newScrollOffset int) {
	newReplyIndex = replyIndex
	newScrollOffset = scrollOffset

	totalLines := postH
	if n := len(replyStarts); n > 0 {
		totalLines = replyStarts[n-1] + replyHeights[n-1]
	}

	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if max := totalLines - paneH; v > max {
			if max < 0 {
				return 0
			}
			return max
		}
		return v
	}

	// revealBelow scrolls the minimum amount to make an item visible when it is
	// partially or fully off-screen below the current viewport.
	revealBelow := func(itemStart, itemH int) int {
		itemEnd := itemStart + itemH - 1
		if itemH <= paneH {
			return clamp(itemEnd - paneH + 1) // align bottom to viewport bottom
		}
		return clamp(itemStart) // taller than pane — show from top
	}

	// revealAbove scrolls the minimum amount to make an item visible when its
	// top is hidden above the current viewport. A taller-than-pane item is
	// bottom-aligned, mirroring revealBelow's top-align, so the user keeps
	// scrolling up through it line by line instead of skipping its body.
	revealAbove := func(itemStart, itemH int) int {
		if itemH <= paneH {
			return clamp(itemStart)
		}
		return clamp(itemStart + itemH - paneH)
	}

	if delta > 0 {
		if replyIndex == -1 {
			viewBottom := scrollOffset + paneH - 1
			if viewBottom >= postH-1 && len(replyStarts) > 0 {
				newReplyIndex = 0
				reply0End := replyStarts[0] + replyHeights[0] - 1
				if reply0End > viewBottom {
					newScrollOffset = revealBelow(replyStarts[0], replyHeights[0])
				}
				// else: reply 0 already visible — keep scrollOffset
			} else {
				newScrollOffset = clamp(scrollOffset + 1)
			}
		} else {
			replyBottom := replyStarts[replyIndex] + replyHeights[replyIndex] - 1
			viewBottom := scrollOffset + paneH - 1
			if replyBottom > viewBottom {
				newScrollOffset = clamp(scrollOffset + 1)
			} else if replyIndex < len(replyStarts)-1 {
				newReplyIndex = replyIndex + 1
				nextEnd := replyStarts[newReplyIndex] + replyHeights[newReplyIndex] - 1
				if nextEnd > viewBottom {
					newScrollOffset = revealBelow(replyStarts[newReplyIndex], replyHeights[newReplyIndex])
				}
				// else: next item already visible — keep scrollOffset
			}
		}
	} else {
		if replyIndex == -1 {
			newScrollOffset = clamp(scrollOffset - 1)
		} else {
			replyTop := replyStarts[replyIndex]
			if replyTop < scrollOffset {
				newScrollOffset = clamp(scrollOffset - 1)
			} else {
				newReplyIndex = replyIndex - 1
				prevStart, prevH := 0, postH
				if newReplyIndex >= 0 {
					prevStart, prevH = replyStarts[newReplyIndex], replyHeights[newReplyIndex]
				}
				if prevStart < scrollOffset {
					newScrollOffset = revealAbove(prevStart, prevH)
				}
				// else: previous item's top is visible — keep scrollOffset
			}
		}
	}
	return newReplyIndex, newScrollOffset
}
