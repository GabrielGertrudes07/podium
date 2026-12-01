package cost

import "database/sql"

func hasTable(db *sql.DB, name string) bool {
	var n string
	return db.QueryRow(`SELECT name FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n) == nil
}
