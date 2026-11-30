package acc

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"setupman/internal/testmode"
)

// steamLibraries finds Steam via the registry and returns its library folders.
func steamLibraries() []string {
	if testmode.On() { // a test run has its own folders (D-207)
		return librariesFromSteam(testmode.Dir("Steam"))
	}
	for _, k := range []struct {
		root registry.Key
		path string
		name string
	}{
		{registry.CURRENT_USER, `Software\Valve\Steam`, "SteamPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"},
		{registry.LOCAL_MACHINE, `SOFTWARE\Valve\Steam`, "InstallPath"},
	} {
		key, err := registry.OpenKey(k.root, k.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := key.GetStringValue(k.name)
		key.Close()
		if err == nil && v != "" {
			return librariesFromSteam(v)
		}
	}
	return nil
}

// documentsDir returns the real Documents folder (follows OneDrive redirection).
func documentsDir() string {
	if testmode.On() {
		return testmode.Dir("Documents")
	}
	p, err := windows.KnownFolderPath(windows.FOLDERID_Documents, 0)
	if err != nil {
		return ""
	}
	return p
}
