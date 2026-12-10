package services

import (
	"context"
	"database/sql"
)

type Vehicle struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	Report     string `json:"report"`
	ObservedAt string `json:"observed_at"`
}
type Fleet struct{ DB *sql.DB }

func (s *Fleet) Get(ctx context.Context, req *Request, rsp *Vehicle) error {
	return recordError(s.DB.QueryRowContext(ctx, `SELECT id, status, report, observed_at FROM fleet WHERE id=?`, req.ID).Scan(&rsp.ID, &rsp.Status, &rsp.Report, &rsp.ObservedAt))
}
