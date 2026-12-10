package services

import (
	"context"
	"database/sql"
	"go-micro.dev/v6/errors"
	"strings"
	"time"
)

type Case struct {
	ID         string    `json:"id"`
	Ride       string    `json:"ride"`
	Title      string    `json:"title"`
	Request    string    `json:"request"`
	Status     string    `json:"status"`
	ResolvedBy string    `json:"resolved_by"`
	ResolvedAt string    `json:"resolved_at"`
	Messages   []Message `json:"messages"`
}
type Cases struct {
	Items []Case `json:"items"`
}
type Message struct {
	CaseID     string `json:"case_id"`
	RequestID  string `json:"request_id"`
	Body       string `json:"body"`
	ApprovedBy string `json:"approved_by"`
	ApprovedAt string `json:"approved_at"`
}
type Support struct {
	DB       *sql.DB
	Approval Approval
}

func (s *Support) List(ctx context.Context, _ *Empty, rsp *Cases) error {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, ride, title, request, status, resolved_by, resolved_at FROM cases ORDER BY id`)
	if err != nil {
		return recordError(err)
	}
	defer rows.Close()
	rsp.Items = []Case{}
	for rows.Next() {
		var c Case
		if err := rows.Scan(&c.ID, &c.Ride, &c.Title, &c.Request, &c.Status, &c.ResolvedBy, &c.ResolvedAt); err != nil {
			return err
		}
		rsp.Items = append(rsp.Items, c)
	}
	return rows.Err()
}
func (s *Support) Get(ctx context.Context, req *Request, rsp *Case) error {
	if err := s.DB.QueryRowContext(ctx, `SELECT id, ride, title, request, status, resolved_by, resolved_at FROM cases WHERE id=?`, req.ID).Scan(&rsp.ID, &rsp.Ride, &rsp.Title, &rsp.Request, &rsp.Status, &rsp.ResolvedBy, &rsp.ResolvedAt); err != nil {
		return recordError(err)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT case_id, request_id, body, approved_by, approved_at FROM messages WHERE case_id=? ORDER BY rowid`, req.ID)
	if err != nil {
		return recordError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.CaseID, &m.RequestID, &m.Body, &m.ApprovedBy, &m.ApprovedAt); err != nil {
			return err
		}
		rsp.Messages = append(rsp.Messages, m)
	}
	return rows.Err()
}

// Send records an explicitly approved message. Delivery is simulated.
func (s *Support) Send(ctx context.Context, req *Message, rsp *Message) error {
	if err := s.Approval.Check(ctx); err != nil {
		return err
	}
	body := strings.TrimSpace(req.Body)
	if body == "" || len(body) > 2000 || req.RequestID == "" || len(req.RequestID) > 100 {
		return errors.BadRequest("vector", "provide a message of 1–2000 bytes and a request ID")
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return recordError(err)
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT case_id, request_id, body, approved_by, approved_at FROM messages WHERE case_id=? AND request_id=?`, req.CaseID, req.RequestID).Scan(&rsp.CaseID, &rsp.RequestID, &rsp.Body, &rsp.ApprovedBy, &rsp.ApprovedAt)
	if err == nil {
		if rsp.Body != body {
			return errors.Conflict("vector", "this request already approved a different message")
		}
		return nil
	}
	if err != sql.ErrNoRows {
		return recordError(err)
	}
	var status string
	if err = tx.QueryRowContext(ctx, `SELECT status FROM cases WHERE id=?`, req.CaseID).Scan(&status); err != nil {
		return recordError(err)
	}
	if status != "open" {
		return errors.Conflict("vector", "case is resolved")
	}
	*rsp = Message{CaseID: req.CaseID, RequestID: req.RequestID, Body: body, ApprovedBy: "Demo operator", ApprovedAt: time.Now().UTC().Format(time.RFC3339)}
	_, err = tx.ExecContext(ctx, `INSERT INTO messages VALUES(?,?,?,?,?)`, rsp.CaseID, rsp.RequestID, rsp.Body, rsp.ApprovedBy, rsp.ApprovedAt)
	if err != nil {
		return recordError(err)
	}
	return tx.Commit()
}
func (s *Support) Resolve(ctx context.Context, req *Request, rsp *Case) error {
	if err := s.Approval.Check(ctx); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE cases SET status='resolved', resolved_by='Demo operator', resolved_at=? WHERE id=? AND status='open'`, time.Now().UTC().Format(time.RFC3339), req.ID)
	if err != nil {
		return recordError(err)
	}
	return s.Get(ctx, req, rsp)
}
