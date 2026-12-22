//go:build !darwin && !linux && !windows

package agent

// hasApp knows no way to look for desktop apps here; agents are found by their command.
func (Machine) hasApp(program) bool { return false }
