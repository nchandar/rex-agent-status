package ui

// autoPick is the default rule: a busy wide pane becomes a board, a tall pane
// stacks its cards with the detail underneath, and the rest sit side by side.
func autoPick(o Options, count int) Layout {
	if count > 6 && o.Width >= 120 {
		return boardLayout{}
	}
	if o.Height >= tallHeight {
		return stackLayout{}
	}
	return sideLayout{}
}
