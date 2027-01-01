package store

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

func FetchUserNames(ctx context.Context, db *sql.DB, ids []int64) ([]string, error) {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		var name string
		if err := db.QueryRowContext(ctx, "SELECT name FROM users WHERE id = $1", id).Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

func TransferBalance(ctx context.Context, db *sql.DB, fromID, toID int64, cents int64) error {
	var bal int64
	if err := db.QueryRowContext(ctx, "SELECT balance_cents FROM accounts WHERE id = $1", fromID).Scan(&bal); err != nil {
		return err
	}
	if bal < cents {
		return errors.New("insufficient funds")
	}
	if _, err := db.ExecContext(ctx, "UPDATE accounts SET balance_cents = balance_cents - $1 WHERE id = $2", cents, fromID); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, "UPDATE accounts SET balance_cents = balance_cents + $1 WHERE id = $2", cents, toID)
	return err
}

func TransferBalanceLocked(ctx context.Context, db *sql.DB, fromID, toID int64, cents int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var bal int64
	if err := tx.QueryRowContext(ctx, "SELECT balance_cents FROM accounts WHERE id = $1 FOR UPDATE", fromID).Scan(&bal); err != nil {
		return err
	}
	if bal < cents {
		return errors.New("insufficient funds")
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET balance_cents = balance_cents - $1 WHERE id = $2", cents, fromID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE accounts SET balance_cents = balance_cents + $1 WHERE id = $2", cents, toID); err != nil {
		return err
	}
	return tx.Commit()
}

func PublishAndNotify(ctx context.Context, db *sql.DB, webhookURL string, postID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE posts SET published = true WHERE id = $1", postID); err != nil {
		return err
	}
	resp, err := http.Post(webhookURL, "application/json", nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return tx.Commit()
}

func RecordOrderAndLedger(ctx context.Context, db *sql.DB, orderID int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "UPDATE orders SET status = 'settled' WHERE id = $1", orderID); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO ledger_entries (order_id) VALUES ($1)", orderID); err != nil {
		return err
	}
	return tx.Commit()
}
