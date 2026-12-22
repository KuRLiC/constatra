//go:build !windows

package tray

// Start is a no-op outside native Windows builds.
func Start(Config) (Controller, error) {
	return Disabled(), nil
}
