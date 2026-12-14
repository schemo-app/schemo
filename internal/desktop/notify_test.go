package desktop

import "testing"

// A tab asked for while the window is still starting waits there, and is given out once.
func TestATabAskedForBeforeTheWindowIsTakenOnce(t *testing.T) {
	host := NewHost()
	host.OpenTab(3)
	host.OpenTab(7)
	host.MarkReady()
	if tab := host.TakeTab(); tab != 7 {
		t.Errorf("TakeTab = %d, want the last tab asked for", tab)
	}
	if tab := host.TakeTab(); tab != 0 {
		t.Errorf("TakeTab = %d, want nothing left", tab)
	}
}
