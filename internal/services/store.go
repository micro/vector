// Package services contains Vector's ride, fleet and support services.
package services

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
	"go-micro.dev/v6/errors"
	"go-micro.dev/v6/metadata"
)

// Open creates a local demonstration database. Each service owns its tables.
func Open(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(`PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL;
 CREATE TABLE IF NOT EXISTS quotes (id TEXT PRIMARY KEY, data TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS bookings (id TEXT PRIMARY KEY, data TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS rides (id TEXT PRIMARY KEY, passenger TEXT NOT NULL, pickup TEXT NOT NULL, destination TEXT NOT NULL, vehicle TEXT NOT NULL, status TEXT NOT NULL, event TEXT NOT NULL, replacement TEXT NOT NULL DEFAULT '', approved_by TEXT NOT NULL DEFAULT '', approved_at TEXT NOT NULL DEFAULT '');
 CREATE TABLE IF NOT EXISTS fleet (id TEXT PRIMARY KEY, status TEXT NOT NULL, report TEXT NOT NULL, observed_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS cases (id TEXT PRIMARY KEY, ride TEXT NOT NULL, title TEXT NOT NULL, request TEXT NOT NULL, status TEXT NOT NULL, resolved_by TEXT NOT NULL DEFAULT '', resolved_at TEXT NOT NULL DEFAULT '');
 CREATE TABLE IF NOT EXISTS messages (case_id TEXT NOT NULL, request_id TEXT NOT NULL, body TEXT NOT NULL, approved_by TEXT NOT NULL, approved_at TEXT NOT NULL, PRIMARY KEY(case_id, request_id));
 `); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Seed inserts missing scenarios without changing an operator's saved work.
func Seed(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`
 INSERT OR IGNORE INTO rides VALUES
 ('VM-1042','Alex Morgan','Central Station','Riverside Office','V-021','interrupted','Ride ended early at 09:14 after a reported vehicle fault.','','',''),
 ('VM-1043','Sam Patel','Market Square','North Campus','V-038','interrupted','Ride stopped at 09:22. Vehicle reports disagree.','','',''),
 ('VM-1044','Jamie Lee','West Park','Central Station','V-014','interrupted','Ride ended at 08:50. A replacement was already arranged.','VM-1044-R','Demo operator','2026-12-10T08:55:00Z');
 INSERT OR IGNORE INTO fleet VALUES
 ('V-021','unavailable','Vehicle reported a sensor fault. Diagnosis has not been independently confirmed.','2026-12-10T09:14:00Z'),
 ('V-038','unknown','Latest status says available; the passenger reports the vehicle stopped. Further investigation is needed.','2026-12-10T09:05:00Z'),
 ('V-014','unavailable','Vehicle reported a fault; recovery is pending.','2026-12-10T08:50:00Z');
 INSERT OR IGNORE INTO cases VALUES
 ('VM-1042','VM-1042','Ride interrupted','My ride stopped before the destination. Can you help me get there?','open','',''),
 ('VM-1043','VM-1043','Conflicting vehicle reports','The vehicle stopped, but the app still shows my ride in progress.','open','',''),
 ('VM-1044','VM-1044','Replacement already booked','Can you confirm what happens next?','open','','');
 `)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Approval is private to this local application. It is not a multi-user auth system.
// Only the desk supplies this credential after an explicit operator submission.
type Approval struct{ Token string }

func (a Approval) Check(ctx context.Context) error {
	token, _ := metadata.Get(ctx, "Vector-Approval")
	if a.Token == "" || token != a.Token {
		return errors.Forbidden("vector", "operator approval required")
	}
	return nil
}
func recordError(err error) error {
	if err == sql.ErrNoRows {
		return errors.NotFound("vector", "record not found")
	}
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	return nil
}

type Request struct {
	ID string `json:"id"`
}
type Empty struct{}
