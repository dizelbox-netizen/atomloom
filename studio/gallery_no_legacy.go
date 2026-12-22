//go:build atomloom_experimental_no_legacy_gallery

package studio

const noLegacyGallery = true

// No fallback to the default legacy roster or caller-supplied paths.
func galleryPayload() ([]byte, error)                          { return []byte("{}"), nil }
func galleryExamples() map[string]galleryExample               { return nil }
func loadLegacyGallery(_ string) (string, string, bool, error) { return "", "", false, nil }
