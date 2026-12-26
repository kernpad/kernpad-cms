package plugin

import "path/filepath"

// ManifestOf returns the manifest of an installed plugin.
func (m *Manager) ManifestOf(id string) (Manifest, error) {
	return readManifestFile(filepath.Join(m.dir, id, "manifest.yaml"))
}
