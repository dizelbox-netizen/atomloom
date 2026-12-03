package sourcebundle

import (
	"encoding/json"
	"testing"
)

func TestRunLedgerStaticPairHasExactSourceIdentity(t *testing.T) {
	files, members := sourceFixture()
	for _, m := range []sourceMember{{name: "webui/assets/research_runs.js", body: "/* synthetic ledger */"}, {name: "webui/assets/portfolio_runs.json", body: "{}"}, {name: "webui/assets/portfolio_runs.csv", body: "id,status\n"}} {
		members = append(members, m)
		files[m.name] = hash([]byte(m.body))
	}
	raw, _ := json.Marshal(files)
	id, err := Verify(raw, sourceArchive(t, members), hash(raw))
	if err != nil || id.Files() != 6 || id.ID() != hash(raw) {
		t.Fatal("exact required static assets rejected by source identity", err)
	}
}

func TestRunLedgerDoesNotAllowOtherDataOrPathAliases(t *testing.T) {
	for _, name := range []string{"state.json", "state.csv", "webui/assets/config.json", "webui/assets/other.csv", "webui/assets/portfolio_runs.JSON", "webui/assets/../portfolio_runs.json", "webui/assets/.hidden.csv", "internal/aistrat/config.json"} {
		files, members := sourceFixture()
		files[name] = hash(nil)
		members = append(members, sourceMember{name: name})
		raw, _ := json.Marshal(files)
		if _, err := Verify(raw, sourceArchive(t, members), hash(raw)); err == nil {
			t.Fatal("asset support admitted an unrelated or aliased path", name)
		}
	}
}

func TestEmbeddedForecastAssetsAreVerifiedWithTheSource(t *testing.T) {
	files, members := sourceFixture()
	for _, name := range []string{"forecast_chart_archive.json", "forecast_gap_range.json", "forecast_price_range.json", "forecast_quantile_range.json"} {
		m := sourceMember{name: "internal/aistrat/" + name, body: "{}"}
		members = append(members, m)
		files[m.name] = hash([]byte(m.body))
	}
	raw, _ := json.Marshal(files)
	if id, err := Verify(raw, sourceArchive(t, members), hash(raw)); err != nil || id.Files() != len(files) {
		t.Fatal("embedded forecast assets rejected by source identity", err)
	}
}

func TestRunLedgerHistoricalPartialBundleIdentityRemainsVerifiable(t *testing.T) {
	files, members := sourceFixture()
	m := sourceMember{name: "webui/assets/research_runs.js", body: "/* old incomplete bundle */"}
	files[m.name] = hash([]byte(m.body))
	members = append(members, m)
	raw, _ := json.Marshal(files)
	if id, err := Verify(raw, sourceArchive(t, members), hash(raw)); err != nil || id.ID() != hash(raw) {
		t.Fatal("historical content identity was reinterpreted as new build admission", err)
	}
}
