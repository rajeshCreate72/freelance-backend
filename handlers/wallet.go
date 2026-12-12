package handlers

import (
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"freelance-backend/db"
	"freelance-backend/middleware"
	"log"
	"net/http"
	"strings"
	"time"

	solanaSDK "github.com/gagliardetto/solana-go"
)

type WalletNonceRequest struct {
	WalletAddress string `json:"wallet_address"`
}

type VerifyWalletRequest struct {
	WalletAddress string `json:"wallet_address"`
	Message       string `json:"message"`
	Signature     string `json:"signature"`
}

// CreateWalletNonce creates a five-minute challenge for a signed-in account.
func CreateWalletNonce(conn *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := middleware.AccountID(r)
		if !ok {
			http.Error(w, "Not authenticated", http.StatusUnauthorized)
			return
		}

		role, ok := middleware.Role(r)
		if !ok {
			http.Error(w, "Invalid account role", http.StatusUnauthorized)
			return
		}

		var req WalletNonceRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}

		req.WalletAddress = strings.TrimSpace(req.WalletAddress)
		if _, err := solanaSDK.PublicKeyFromBase58(req.WalletAddress); err != nil {
			http.Error(w, "Invalid Solana wallet address", http.StatusBadRequest)
			return
		}

		// 32 random bytes make the nonce hard to guess.
		randomBytes := make([]byte, 32)
		if _, err := rand.Read(randomBytes); err != nil {
			log.Printf("wallet nonce: secure random generation failed: %v", err)
			http.Error(w, "Could not create wallet nonce", http.StatusInternalServerError)
			return
		}
		nonce := base64.RawURLEncoding.EncodeToString(randomBytes)

		expiresAt := time.Now().UTC().Add(5 * time.Minute)
		if err := db.CreateWalletNonce(
			r.Context(),
			conn,
			accountID,
			role,
			req.WalletAddress,
			nonce,
			expiresAt,
		); err != nil {
			log.Printf("wallet nonce: database insert failed (role=%s): %v", role, err)
			http.Error(w, "Could not save wallet nonce", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"wallet_address": req.WalletAddress,
			"nonce":          nonce,
			"expires_at":     expiresAt.UTC().Format(time.RFC3339),
			"message": fmt.Sprintf(
				"Sign this nonce to prove you control wallet %s: %s",
				req.WalletAddress,
				nonce,
			),
		})
	}
}

// VerifyWalletSignature verifies the exact nonce message and links the wallet
// to the authenticated account. The nonce is consumed atomically with the link.
func VerifyWalletSignature(conn *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accountID, ok := middleware.AccountID(r)
		if !ok {
			http.Error(w, "Not authenticated", http.StatusUnauthorized)
			return
		}

		role, ok := middleware.Role(r)
		if !ok || (role != "client" && role != "freelancer") {
			http.Error(w, "Invalid account role", http.StatusUnauthorized)
			return
		}

		var req VerifyWalletRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		req.WalletAddress = strings.TrimSpace(req.WalletAddress)
		wallet, err := solanaSDK.PublicKeyFromBase58(req.WalletAddress)
		if err != nil {
			http.Error(w, "Invalid Solana wallet address", http.StatusBadRequest)
			return
		}

		prefix := fmt.Sprintf(
			"Sign this nonce to prove you control wallet %s: ",
			req.WalletAddress,
		)
		if !strings.HasPrefix(req.Message, prefix) {
			http.Error(w, "Signed message does not match the wallet challenge", http.StatusBadRequest)
			return
		}
		nonce := strings.TrimPrefix(req.Message, prefix)
		if nonce == "" || strings.ContainsAny(nonce, " \r\n\t") {
			http.Error(w, "Invalid wallet challenge", http.StatusBadRequest)
			return
		}

		signature, err := base64.StdEncoding.DecodeString(req.Signature)
		if err != nil || len(signature) != ed25519.SignatureSize ||
			!ed25519.Verify(ed25519.PublicKey(wallet[:]), []byte(req.Message), signature) {
			http.Error(w, "Invalid wallet signature", http.StatusUnauthorized)
			return
		}

		if err := db.ConsumeWalletNonceAndLinkWallet(
			r.Context(), conn, accountID, role, req.WalletAddress, nonce,
		); err != nil {
			if errors.Is(err, db.ErrInvalidWalletNonce) {
				http.Error(w, err.Error(), http.StatusUnauthorized)
				return
			}
			if errors.Is(err, db.ErrWalletAlreadyLinked) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			http.Error(w, "Could not link wallet", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"wallet_address": req.WalletAddress,
			"verified":       true,
		})
	}
}
