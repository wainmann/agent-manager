//go:build !windows

package crush

// A POSIX shell runs the hooks Crush is given, and a report from them
// proves it comes from the launched agent.
var wireHooks = addHooks
