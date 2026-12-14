package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"freelance-backend/db"
	"freelance-backend/internal/solana"
	"freelance-backend/middleware"
	"log"
	"net/http"
	"strconv"

	solanaSDK "github.com/gagliardetto/solana-go"
)

var (
	errEscrowNotFunded    = errors.New("escrow is not funded")
	errEscrowAccessDenied = errors.New("account cannot access this escrow")
)

// verifyJobEscrow derives the only escrow PDA valid for this job and checks
// the on-chain terms against the backend job, assignment, and verified wallets.
func verifyJobEscrow(
	r *http.Request,
	conn *sql.DB,
	solanaClient *solana.Client,
	jobID string,
	accountID string,
	role string,
) (db.JobEscrowContext, solanaSDK.PublicKey, *solana.EscrowState, error) {
	job, err := db.GetJobEscrowContext(r.Context(), conn, jobID)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, err
	}
	if (role == "client" && job.ClientID != accountID) ||
		(role == "freelancer" && job.FreelancerID != accountID) {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, errEscrowAccessDenied
	}

	solanaJobID, err := strconv.ParseUint(job.SolanaJobID, 10, 64)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, errors.New("invalid Solana job ID")
	}
	budget, err := strconv.ParseUint(job.BudgetLamports, 10, 64)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, errors.New("invalid job budget")
	}
	clientWallet, err := solanaSDK.PublicKeyFromBase58(job.ClientWallet)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, errors.New("invalid linked client wallet")
	}
	freelancerWallet, err := solanaSDK.PublicKeyFromBase58(job.FreelancerWallet)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, errors.New("invalid linked freelancer wallet")
	}

	address, state, err := solanaClient.GetVerifiedEscrow(
		r.Context(), clientWallet, freelancerWallet, solanaJobID, budget,
	)
	if err != nil {
		return db.JobEscrowContext{}, solanaSDK.PublicKey{}, nil, err
	}

	return job, address, state, nil
}

func recordVerifiedFunding(
	r *http.Request,
	conn *sql.DB,
	job db.JobEscrowContext,
	state *solana.EscrowState,
) error {
	if state.Status != solana.StatusFunded && state.Status != solana.StatusAccepted {
		return errEscrowNotFunded
	}
	amount, err := strconv.ParseInt(job.BudgetLamports, 10, 64)
	if err != nil {
		return err
	}
	return db.RecordEscrowFunding(r.Context(), conn, job.ID, amount)
}

// VerifyEscrowFunding persists a funded_jobs row only after RPC confirms the
// POST /jobs/{job_id}/escrow/verify-funding
// canonical escrow PDA contains the exact assigned job terms and is funded.
func VerifyEscrowFunding(
	conn *sql.DB,
	solanaClient *solana.Client,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if solanaClient == nil {
			http.Error(w, "Solana RPC verification is not configured", http.StatusServiceUnavailable)
			return
		}
		role, ok := middleware.Role(r)
		if !ok || role != "client" {
			http.Error(w, "Only the client can verify escrow funding", http.StatusForbidden)
			return
		}
		clientID, ok := middleware.AccountID(r)
		if !ok {
			http.Error(w, "Not authenticated", http.StatusUnauthorized)
			return
		}
		jobID := r.PathValue("job_id")
		if !uuidPattern.MatchString(jobID) {
			http.Error(w, "Invalid job ID", http.StatusBadRequest)
			return
		}

		job, address, state, err := verifyJobEscrow(r, conn, solanaClient, jobID, clientID, role)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Job assignment or verified wallet is missing", http.StatusConflict)
			return
		}
		if errors.Is(err, errEscrowAccessDenied) {
			http.Error(w, "Only the job owner can verify funding", http.StatusForbidden)
			return
		}
		if err != nil {
			if errors.Is(err, solana.ErrEscrowTermsMismatch) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			log.Printf("escrow verification failed for job %s: %v", jobID, err)
			http.Error(w, "Could not verify escrow with Solana RPC", http.StatusBadGateway)
			return
		}
		if err := recordVerifiedFunding(r, conn, job, state); err != nil {
			if errors.Is(err, errEscrowNotFunded) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			http.Error(w, "Could not save verified funding state", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"job_id":                 job.ID,
			"escrow_address":         address.String(),
			"funded":                 true,
			"funded_amount_lamports": job.BudgetLamports,
			"escrow_status":          state.Status.String(),
		})
	}
}
