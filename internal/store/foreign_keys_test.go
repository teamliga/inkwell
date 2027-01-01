package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func names(t *testing.T, db *sql.DB, query string) []string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func TestReferencesToAccountsEndWithTheAccount(t *testing.T) {
	s := open(t, filepath.Join(t.TempDir(), "fk.db"))
	defer s.Close()
	for table, col := range map[string]string{"matches": "judge_id", "games": "recorded_by", "pages": "updated_by"} {
		var parent, onDelete string
		err := s.db.QueryRow(`SELECT "table", on_delete FROM pragma_foreign_key_list(?) WHERE "from" = ?`, table, col).Scan(&parent, &onDelete)
		if err != nil || parent != "accounts" || onDelete != "SET NULL" {
			t.Errorf("%s.%s references %q on delete %q (%v)", table, col, parent, onDelete, err)
		}
	}
}
