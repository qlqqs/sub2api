package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
)

func (r *oauthImportAccountStore) CreateJob(ctx context.Context, owner int64, run string, j oauthimport.Job) (oauthimport.Job, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return j, false, err
	}
	defer tx.Rollback()
	// Serialize admission across workers, including workers retiring after HUP.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7200261230)`); err != nil {
		return j, false, err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_import_jobs WHERE job_id=$1)`, j.ID).Scan(&exists); err != nil {
		return j, false, err
	}
	if exists {
		_ = tx.Rollback()
		prior, err := r.GetJob(ctx, owner, j.ID)
		return prior, false, err
	}
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_import_jobs WHERE NOT done AND lease_until>now())`).Scan(&exists); err != nil {
		return j, false, err
	}
	if exists {
		return j, false, oauthimport.ErrBusy
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return j, false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO oauth_import_jobs(job_id,owner_id,run_id,snapshot,lease_until) VALUES($1,$2,$3,$4,now()+interval '15 seconds')`, j.ID, owner, run, string(raw))
	if err != nil {
		return j, false, err
	}
	return j, true, tx.Commit()
}
func (r *oauthImportAccountStore) UpdateJob(ctx context.Context, owner int64, run string, j oauthimport.Job) (bool, error) {
	raw, err := json.Marshal(j)
	if err != nil {
		return false, err
	}
	var cancelled bool
	err = r.db.QueryRowContext(ctx, `UPDATE oauth_import_jobs SET snapshot=$4,done=$5,lease_until=now()+interval '15 seconds',updated_at=now() WHERE job_id=$1 AND owner_id=$2 AND run_id=$3 AND (NOT done OR $5) AND (done OR lease_until>now()) RETURNING cancelled`, j.ID, owner, run, string(raw), j.Done).Scan(&cancelled)
	if errors.Is(err, sql.ErrNoRows) {
		return true, oauthimport.ErrNotFound
	}
	return cancelled, err
}
func (r *oauthImportAccountStore) GetJob(ctx context.Context, owner int64, id string) (oauthimport.Job, error) {
	var j oauthimport.Job
	var raw []byte
	var expired bool
	err := r.db.QueryRowContext(ctx, `SELECT snapshot,NOT done AND lease_until<=now() FROM oauth_import_jobs WHERE job_id=$1 AND owner_id=$2`, id, owner).Scan(&raw, &expired)
	if errors.Is(err, sql.ErrNoRows) {
		return j, oauthimport.ErrNotFound
	}
	if err != nil {
		return j, err
	}
	if err = json.Unmarshal(raw, &j); err != nil {
		return j, err
	}
	if expired {
		j.Done = true
		j.Recovered = true
		for i := range j.Rows {
			if j.Rows[i].State == "queued" || j.Rows[i].State == "running" {
				j.Rows[i].State = "failed"
				j.Rows[i].Reason = "task_interrupted"
				j.Rows[i].NextRetryAt = nil
			}
		}
	}
	j.ServerTime = time.Now()
	return j, nil
}
func (r *oauthImportAccountStore) CancelJob(ctx context.Context, owner int64, id string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE oauth_import_jobs SET cancelled=true WHERE job_id=$1 AND owner_id=$2`, id, owner)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return oauthimport.ErrNotFound
	}
	return err
}
