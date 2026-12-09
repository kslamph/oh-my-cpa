package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// addUsageFactsClientAbortsTx adds the client_aborts counter to every usage fact table that lacks it.
//
// The condition is why this is Go rather than SQL, as for addReleaseCheckTruncatedTx. The
// fork's production database applied this change as its own migration 072 before upstream
// took that number, so the columns already exist there while a fresh database has none.
func addUsageFactsClientAbortsTx(ctx context.Context, tx *sql.Tx, db *DB) error {
	if tx == nil {
		return errors.New("migration transaction is required")
	}
	for _, table := range []string{usageFactsFineTable, usageFactsDailyTable, usageFactsLocalTable} {
		exists, err := tableHasColumn(ctx, tx, table, "client_aborts")
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := tx.ExecContext(ctx, `ALTER TABLE `+table+` ADD COLUMN client_aborts INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("add %s.client_aborts: %w", table, err)
		}
	}
	return nil
}
