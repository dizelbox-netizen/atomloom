package studio

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

const maxManagedGalleryExamples = 128

var managedGalleryID = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

type managedGalleryMeta struct {
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Help        string `json:"help"`
	Format      string `json:"format"`
}

type managedGalleryItem struct {
	meta    managedGalleryMeta
	fixture func() (string, string)
}

type managedGalleryProjection struct {
	Lazy bool               `json:"lazy"`
	Meta managedGalleryMeta `json:"meta"`
}

func managedGallerySourcePrefix(format string) string {
	switch format {
	case "loom":
		return "loom 1;"
	case "loom_bundle":
		return "loom bundle 1;"
	default:
		return ""
	}
}

func validManagedGalleryItem(id string, item managedGalleryItem) bool {
	if len(id) > 64 || !managedGalleryID.MatchString(id) || item.fixture == nil || managedGallerySourcePrefix(item.meta.Format) == "" {
		return false
	}
	valid := func(s string, max int) bool {
		return s != "" && len(s) <= max && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
			!strings.ContainsAny(s, "\x00\r\n")
	}
	return valid(item.meta.Label, 128) && valid(item.meta.Kind, 96) &&
		valid(item.meta.Description, 320) && valid(item.meta.Help, 768)
}
