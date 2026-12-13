package db

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

type Job struct {
	ID                      string    `json:"id"`
	SolanaJobID             string    `json:"solana_job_id"`
	ClientID                string    `json:"client_id"`
	Title                   string    `json:"title"`
	Description             string    `json:"description"`
	BudgetLamports          string    `json:"budget_lamports"`
	CreatedAt               time.Time `json:"created_at"`
	AssignmentStatus        string    `json:"assignment_status,omitempty"`
	Funded                  bool      `json:"funded"`
	FreelancerWalletAddress string    `json:"freelancer_wallet_address,omitempty"`
}

// ClientJob is the response shape for GET /clients/me/jobs. Nullable fields
// remain present so every job object has the same keys.
type ClientJob struct {
	ID                      string    `json:"id"`
	SolanaJobID             string    `json:"solana_job_id"`
	ClientID                string    `json:"client_id"`
	Title                   string    `json:"title"`
	Description             string    `json:"description"`
	BudgetLamports          string    `json:"budget_lamports"`
	CreatedAt               time.Time `json:"created_at"`
	AssignmentStatus        *string   `json:"assignment_status"`
	Funded                  bool      `json:"funded"`
	FreelancerWalletAddress *string   `json:"freelancer_wallet_address"`
}

// JobEscrowContext contains the verified parties and terms needed to derive
// and validate this job's escrow PDA.
type JobEscrowContext struct {
	Job
	FreelancerID     string
	ClientWallet     string
	FreelancerWallet string
}

type Application struct {
	ID           string    `json:"id"`
	JobID        string    `json:"job_id"`
	FreelancerID string    `json:"freelancer_id"`
	CreatedAt    time.Time `json:"created_at"`
}

// JobApplication contains applicant details shown to the job's owner.
type JobApplication struct {
	ID                      string    `json:"id"`
	JobID                   string    `json:"job_id"`
	FreelancerID            string    `json:"freelancer_id"`
	FreelancerUsername      string    `json:"freelancer_username"`
	FreelancerWalletAddress string    `json:"freelancer_wallet_address,omitempty"`
	CreatedAt               time.Time `json:"created_at"`
	AssignmentStatus        string    `json:"assignment_status,omitempty"`
}

type FreelancerApplication struct {
	ID               string    `json:"id"`
	JobID            string    `json:"job_id"`
	JobTitle         string    `json:"job_title"`
	Description      string    `json:"description"`
	BudgetLamports   string    `json:"budget_lamports"`
	AppliedAt        time.Time `json:"applied_at"`
	AssignedToYou    bool      `json:"assigned_ty"`
	AssignmentStatus string    `json:"assignment_status,omitempty"`
	Funded           bool      `json:"funded"`
}

func CreateJob(
	ctx context.Context,
	conn *sql.DB,
	clientID string,
	title string,
	description string,
	budgetLamports int64,
) (Job, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback()

	const insertJob = `
		INSERT INTO jobs (
			client_id,
			title,
			description,
			budget_lamports
		)
		VALUES ($1, $2, $3, $4)
		RETURNING
			id::text,
			solana_job_id::text,
			client_id::text,
			title,
			description,
			budget_lamports::text,
			created_at
	`

	var job Job
	err = tx.QueryRowContext(
		ctx,
		insertJob,
		clientID,
		title,
		description,
		budgetLamports,
	).Scan(
		&job.ID,
		&job.SolanaJobID,
		&job.ClientID,
		&job.Title,
		&job.Description,
		&job.BudgetLamports,
		&job.CreatedAt,
	)
	if err != nil {
		return Job{}, err
	}

	if err := tx.Commit(); err != nil {
		return Job{}, err
	}

	job.BudgetLamports = strconv.FormatInt(budgetLamports, 10)

	return job, nil
}

// ListJobs returns all jobs, newest first.
func ListJobs(ctx context.Context, conn *sql.DB) ([]Job, error) {
	const query = `
		SELECT
			j.id::text,
			j.solana_job_id::text,
			j.client_id::text,
			j.title,
			j.description,
			j.budget_lamports::text,
			j.created_at
		FROM jobs j
		ORDER BY j.created_at DESC
	`

	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]Job, 0)

	for rows.Next() {
		var job Job

		if err := rows.Scan(
			&job.ID,
			&job.SolanaJobID,
			&job.ClientID,
			&job.Title,
			&job.Description,
			&job.BudgetLamports,
			&job.CreatedAt,
		); err != nil {
			return nil, err
		}

		jobs = append(jobs, job)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return jobs, nil
}

// GetJobByID finds one job using its backend UUID.
func GetJobByID(
	ctx context.Context,
	conn *sql.DB,
	jobID string,
) (Job, error) {
	const query = `
		SELECT
			j.id::text,
			j.solana_job_id::text,
			j.client_id::text,
			j.title,
			j.description,
			j.budget_lamports::text,
			j.created_at
		FROM jobs j
		WHERE j.id = $1
	`

	var job Job
	err := conn.QueryRowContext(ctx, query, jobID).Scan(
		&job.ID,
		&job.SolanaJobID,
		&job.ClientID,
		&job.Title,
		&job.Description,
		&job.BudgetLamports,
		&job.CreatedAt,
	)
	if err != nil {
		return Job{}, err
	}

	return job, nil
}

// GetJobEscrowContext returns a job's selected freelancer and their linked
// wallet addresses. Escrow checks require both parties to have verified wallets.
func GetJobEscrowContext(
	ctx context.Context,
	conn *sql.DB,
	jobID string,
) (JobEscrowContext, error) {
	const query = `
		SELECT
			j.id::text,
			j.solana_job_id::text,
			j.client_id::text,
			j.title,
			j.description,
			j.budget_lamports::text,
			j.created_at,
			ja.freelancer_id::text,
			cw.wallet_address,
			fw.wallet_address
		FROM jobs AS j
		JOIN job_assignments AS ja ON ja.job_id = j.id
		JOIN account_wallets AS cw
		  ON cw.account_id = j.client_id AND cw.role = 'client'
		JOIN account_wallets AS fw
		  ON fw.account_id = ja.freelancer_id AND fw.role = 'freelancer'
		WHERE j.id = $1
	`

	var result JobEscrowContext
	err := conn.QueryRowContext(ctx, query, jobID).Scan(
		&result.ID,
		&result.SolanaJobID,
		&result.ClientID,
		&result.Title,
		&result.Description,
		&result.BudgetLamports,
		&result.CreatedAt,
		&result.FreelancerID,
		&result.ClientWallet,
		&result.FreelancerWallet,
	)
	return result, err
}

func CreateApplication(
	ctx context.Context,
	conn *sql.DB,
	jobID string,
	freelancerID string,
) (Application, error) {
	var exists bool
	err := conn.QueryRowContext(
		ctx,
		`SELECT EXISTS (SELECT 1 FROM jobs WHERE id = $1)`,
		jobID,
	).Scan(&exists)
	if err != nil {
		return Application{}, err
	}
	if !exists {
		return Application{}, ErrJobNotFound
	}

	const query = `
		INSERT INTO applications (job_id, freelancer_id)
		VALUES ($1, $2)
		RETURNING id::text, job_id::text, freelancer_id::text, created_at
	`

	var application Application
	err = conn.QueryRowContext(
		ctx,
		query,
		jobID,
		freelancerID,
	).Scan(
		&application.ID,
		&application.JobID,
		&application.FreelancerID,
		&application.CreatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return Application{}, ErrApplicationAlreadyExists
		}
		return Application{}, err
	}

	return application, nil
}

// ListApplicationsForClientJob returns applicants only if the client owns the job.
// It returns ErrJobNotFound when the job doesn't exist or belongs to another client.
func ListApplicationsForClientJob(
	ctx context.Context,
	conn *sql.DB,
	jobID string,
	clientID string,
) ([]JobApplication, error) {
	var clientOwnsJob bool

	err := conn.QueryRowContext(
		ctx,
		`SELECT EXISTS (
			SELECT 1 FROM jobs WHERE id = $1 AND client_id = $2
		)`,
		jobID,
		clientID,
	).Scan(&clientOwnsJob)
	if err != nil {
		return nil, err
	}
	if !clientOwnsJob {
		return nil, ErrJobNotFound
	}

	const query = `
		SELECT
			a.id::text,
			a.job_id::text,
			a.freelancer_id::text,
			f.username,
			COALESCE(aw.wallet_address, ''),
			a.created_at,
			COALESCE(assignment_status.name, '')
		FROM applications a
		JOIN freelancers f ON f.id = a.freelancer_id
		LEFT JOIN account_wallets AS aw
		  ON aw.account_id = a.freelancer_id AND aw.role = 'freelancer'
		LEFT JOIN job_assignments AS ja
		  ON ja.job_id = a.job_id AND ja.freelancer_id = a.freelancer_id
		LEFT JOIN assignment_statuses AS assignment_status
		  ON assignment_status.id = ja.status_id
		WHERE a.job_id = $1
		ORDER BY a.created_at DESC
	`

	rows, err := conn.QueryContext(ctx, query, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	applications := make([]JobApplication, 0)

	for rows.Next() {
		var application JobApplication

		if err := rows.Scan(
			&application.ID,
			&application.JobID,
			&application.FreelancerID,
			&application.FreelancerUsername,
			&application.FreelancerWalletAddress,
			&application.CreatedAt,
			&application.AssignmentStatus,
		); err != nil {
			return nil, err
		}

		applications = append(applications, application)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return applications, nil
}

// ListApplicationsByFreelancer returns jobs a freelancer applied to.
func ListApplicationsByFreelancer(
	ctx context.Context,
	conn *sql.DB,
	freelancerID string,
) ([]FreelancerApplication, error) {
	const query = `
		SELECT
			a.id::text,
			a.job_id::text,
			j.title,
			j.description,
			j.budget_lamports::text,
			a.created_at,
			(a.assigned_ty AND ja.job_id IS NOT NULL) AS assigned_ty,
			COALESCE(assignment_status.name, ''),
			EXISTS (SELECT 1 FROM funded_jobs fj WHERE fj.job_id = j.id)
		FROM applications a
		JOIN jobs j ON j.id = a.job_id
		LEFT JOIN job_assignments AS ja
		  ON ja.job_id = a.job_id AND ja.freelancer_id = a.freelancer_id
		LEFT JOIN assignment_statuses AS assignment_status
		  ON assignment_status.id = ja.status_id
		WHERE a.freelancer_id = $1
		ORDER BY a.created_at DESC
	`

	rows, err := conn.QueryContext(ctx, query, freelancerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	applications := make([]FreelancerApplication, 0)

	for rows.Next() {
		var application FreelancerApplication

		if err := rows.Scan(
			&application.ID,
			&application.JobID,
			&application.JobTitle,
			&application.Description,
			&application.BudgetLamports,
			&application.AppliedAt,
			&application.AssignedToYou,
			&application.AssignmentStatus,
			&application.Funded,
		); err != nil {
			return nil, err
		}

		applications = append(applications, application)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return applications, nil
}

// ListJobsByClient returns a client's jobs, newest first.
func ListJobsByClient(
	ctx context.Context,
	conn *sql.DB,
	clientID string,
) ([]ClientJob, error) {
	const query = `
		SELECT
			j.id::text,
			j.solana_job_id::text,
			j.client_id::text,
			j.title,
			j.description,
			j.budget_lamports::text,
			j.created_at,
			assignment_status.name,
			EXISTS (SELECT 1 FROM funded_jobs fj WHERE fj.job_id = j.id),
			fw.wallet_address
		FROM jobs j
		LEFT JOIN job_assignments AS ja ON ja.job_id = j.id
		LEFT JOIN assignment_statuses AS assignment_status
		  ON assignment_status.id = ja.status_id
		LEFT JOIN account_wallets AS fw
		  ON fw.account_id = ja.freelancer_id AND fw.role = 'freelancer'
		WHERE j.client_id = $1
		ORDER BY j.created_at DESC
	`

	rows, err := conn.QueryContext(ctx, query, clientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]ClientJob, 0)

	for rows.Next() {
		var job ClientJob
		var assignmentStatus sql.NullString
		var freelancerWallet sql.NullString

		if err := rows.Scan(
			&job.ID,
			&job.SolanaJobID,
			&job.ClientID,
			&job.Title,
			&job.Description,
			&job.BudgetLamports,
			&job.CreatedAt,
			&assignmentStatus,
			&job.Funded,
			&freelancerWallet,
		); err != nil {
			return nil, err
		}
		if assignmentStatus.Valid {
			job.AssignmentStatus = &assignmentStatus.String
		}
		if freelancerWallet.Valid {
			job.FreelancerWalletAddress = &freelancerWallet.String
		}

		jobs = append(jobs, job)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return jobs, nil
}

// RecordEscrowFunding should be called only after funding has been verified on chain.
// It creates a funded_jobs row only when a real funded amount is known.
func RecordEscrowFunding(
	ctx context.Context,
	conn *sql.DB,
	jobID string,
	fundedAmountLamports int64,
) error {
	if fundedAmountLamports <= 0 {
		return ErrFundedAmountPositive
	}

	result, err := conn.ExecContext(
		ctx,
		`INSERT INTO funded_jobs (job_id, funded_amount_lamports)
		 VALUES ($1, $2)
		 ON CONFLICT (job_id) DO UPDATE
		 SET funded_amount_lamports = EXCLUDED.funded_amount_lamports
		 WHERE funded_jobs.funded_amount_lamports = EXCLUDED.funded_amount_lamports`,
		jobID,
		fundedAmountLamports,
	)
	if err != nil {
		return err
	}

	rowsUpdated, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsUpdated != 1 {
		return ErrJobAlreadyFunded
	}

	return nil
}
