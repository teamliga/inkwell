package importer

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func fixtureOptions(t *testing.T, dataDir string, log *strings.Builder) Options {
	return Options{Source: NewDir(fixtureSite), DataDir: dataDir, MapOptions: MapOptions{OldRulesThrough: 1},
		Log: func(format string, args ...any) { fmt.Fprintf(log, format+"\n", args...) }}
}

func run(t *testing.T, db *testDB, opt Options) *Result {
	t.Helper()
	res, err := Run(context.Background(), db.st, opt)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestImportFixture(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	if err := db.st.AddAlias(ctx, "nova", "owl-nova", "renamed in Saison 2"); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	var log strings.Builder
	res := run(t, db, fixtureOptions(t, dataDir, &log))
	if res.Report.Failed() || res.Report.Checks == 0 {
		t.Errorf("report:\n%s", res.Report)
	}
	for _, want := range []string{
		"elo S2 D2 tufts: losses 4 here, 2 on the original (2 games for Frost Ferrets in match:23 count on another row there)",
		"elo S2 D2: bandit only here: plays only for Velvet Wolves in match:19, which the original lists on no row",
		"elo S2 D2 lupa: elo 1227 here, 1229 on the original",
	} {
		if !slices.Contains(res.Report.Expected, want) {
			t.Errorf("expected difference %q missing:\n%s", want, res.Report)
		}
	}
	for _, e := range res.Report.Expected {
		if strings.Contains(e, "S1") {
			t.Errorf("Saison 1 has no merged player or sub, yet: %s", e)
		}
	}
	if res.Diff.Empty() || len(res.Diff.Files.New) == 0 {
		t.Errorf("first import:\n%s", res.Diff)
	}
	for _, f := range res.Diff.Files.New {
		if _, err := os.Stat(filepath.Join(dataDir, f)); err != nil {
			t.Errorf("file %s: %v", f, err)
		}
	}
	if got := db.query(t, "SELECT count(*) FROM players WHERE slug = 'nova'"); got != "0" {
		t.Errorf("%s players named nova", got)
	}
	t.Logf("first import:\n%s%s", res.Diff, res.Report)

	v := db.dataVersion(t)
	again := run(t, db, fixtureOptions(t, dataDir, &log))
	if !again.Diff.Empty() || len(again.Diff.Files.New) > 0 || again.Report.Failed() {
		t.Errorf("second import:\n%s%s", again.Diff, again.Report)
	}
	if got := db.dataVersion(t); got != v {
		t.Errorf("data_version %d → %d after a second import", v, got)
	}
}

func TestImportMergesOnceTheAliasExists(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles = true
	opt.Force = true
	if first := run(t, db, opt); !first.Report.Failed() {
		t.Errorf("without the alias, nova and owl-nova verified:\n%s", first.Report)
	}
	if !strings.Contains(log.String(), "inkwell alias add nova owl-nova # ") {
		t.Errorf("no alias suggestion for nova in the log:\n%s", log.String())
	}
	if got := db.query(t, "SELECT count(*) FROM players WHERE slug IN ('nova', 'owl-nova')"); got != "2" {
		t.Fatalf("%s players nova/owl-nova before the alias", got)
	}
	if err := db.st.AddAlias(ctx, "nova", "owl-nova", ""); err != nil {
		t.Fatal(err)
	}
	opt.Force = false
	res := run(t, db, opt)
	if got := db.query(t, "SELECT slug FROM players WHERE slug IN ('nova', 'owl-nova')"); got != "owl-nova" {
		t.Errorf("players after the alias = %s", got)
	}
	if !strings.Contains(res.Diff.String(), "  − player:nova  ") || res.Report.Failed() {
		t.Errorf("import after the alias:\n%s%s", res.Diff, res.Report)
	}
}

func TestImportVerifiesAroundAnEditedDuplicate(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	var log strings.Builder
	opt := fixtureOptions(t, t.TempDir(), &log)
	opt.NoFiles, opt.Force = true, true
	run(t, db, opt)
	nova := db.id(t, "SELECT id FROM players WHERE slug = 'nova'")
	p, err := db.st.PlayerAdmin(ctx, nova, 0)
	must(t, err)
	p.Nickname = ptr("Supernova")
	must(t, db.st.UpdatePlayer(ctx, nova, p.PlayerSettings, nil))
	must(t, db.st.AddAlias(ctx, "nova", "owl-nova", ""))
	opt.Force = false
	res := run(t, db, opt)
	if res.Report.Failed() || !res.Applied {
		t.Errorf("import with an edited duplicate:\n%s%s", res.Diff, res.Report)
	}
	if got := db.query(t, "SELECT nickname FROM players WHERE slug = 'nova'"); got != "Supernova" {
		t.Errorf("nova's nickname = %q", got)
	}
}

func TestDryRunLeavesTheDatabaseAlone(t *testing.T) {
	db := newTestDB(t)
	apply(t, db, testPlan())
	files := func() [][]byte {
		var out [][]byte
		for _, suffix := range []string{"", "-wal"} {
			b, _ := os.ReadFile(db.path + suffix)
			out = append(out, b)
		}
		return out
	}
	before, v := files(), db.dataVersion(t)
	dataDir := t.TempDir()
	var log strings.Builder
	opt := fixtureOptions(t, dataDir, &log)
	opt.DryRun = true
	res := run(t, db, opt)

	if tableDiff(t, res.Diff, "matches").Added == nil || len(res.Diff.Files.New) == 0 {
		t.Errorf("dry run diff:\n%s", res.Diff)
	}
	after := files()
	for i := range before {
		if !bytes.Equal(before[i], after[i]) {
			t.Errorf("database file %d changed in a dry run", i)
		}
	}
	if got := db.dataVersion(t); got != v {
		t.Errorf("data_version %d → %d in a dry run", v, got)
	}
	if entries, _ := os.ReadDir(dataDir); len(entries) != 0 {
		t.Errorf("a dry run wrote %d entries to the data directory", len(entries))
	}
	if got := db.query(t, "SELECT count(*) FROM matches"); got != "3" {
		t.Errorf("%s matches after the dry run", got)
	}
}

// wrongTable is the fixture with one point too many for a team on the original.
type wrongTable struct{ Source }

func (w wrongTable) JSON(ctx context.Context, path string, v any) error {
	err := w.Source.JSON(ctx, path, v)
	if st, ok := v.(*Standings); ok && err == nil && path == "/api/table/1?season=1" {
		st.Rows[0].Points++
	}
	return err
}

func TestRunWritesNothingWhenVerificationFails(t *testing.T) {
	db := newTestDB(t)
	dataDir := t.TempDir()
	var log strings.Builder
	opt := fixtureOptions(t, dataDir, &log)
	opt.Source = wrongTable{opt.Source}
	v := db.dataVersion(t)
	res := run(t, db, opt)
	if !res.Report.Failed() || res.Applied || res.Diff.Empty() {
		t.Fatalf("applied %v, report:\n%s", res.Applied, res.Report)
	}
	if got := db.query(t, "SELECT count(*) FROM matches"); got != "0" || db.dataVersion(t) != v {
		t.Errorf("%s matches written despite the failed report", got)
	}
	if entries, _ := os.ReadDir(dataDir); len(entries) != 0 {
		t.Errorf("%d entries written to the data directory", len(entries))
	}

	opt.Force = true
	res = run(t, db, opt)
	if !res.Applied || !res.Report.Failed() {
		t.Fatalf("forced run: applied %v", res.Applied)
	}
	if got := db.query(t, "SELECT count(*) FROM matches"); got != "30" {
		t.Errorf("%s matches after a forced run", got)
	}
	if entries, _ := os.ReadDir(dataDir); len(entries) == 0 {
		t.Error("a forced run wrote no files")
	}
}
