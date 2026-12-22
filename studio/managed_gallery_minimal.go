//go:build atomloom_experimental_minimal_managed_gallery

package studio

const minimalManagedGallery = true

const minimalManagedFixtureID = "synthetic-record-count"

const minimalManagedFixtureSource = `loom 1;
formula synthetic_record_count;
input rows:records;
let counted = records.count@1.0.0(rows=$inputs.rows);
output count=$steps.counted;
`

const minimalManagedFixtureInputs = `{"rows":[{"part":"A"},{"part":"B"}]}`

// No disk paths, external sources, or fallback to the default managed roster.
var managedGallery = map[string]managedGalleryItem{
	minimalManagedFixtureID: {
		meta: managedGalleryMeta{
			Label:       "Посчитать строки",
			Kind:        "Таблицы",
			Description: "Считает строки в небольшом учебном списке.",
			Help:        "Передайте массив записей. Формула вернёт число строк и не меняет записи.",
			Format:      "loom",
		},
		fixture: func() (string, string) { return minimalManagedFixtureSource, minimalManagedFixtureInputs },
	},
}
