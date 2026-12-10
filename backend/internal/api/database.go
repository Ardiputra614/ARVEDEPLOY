package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/arvedeploy/arvedeploy/internal/crypto"
	"github.com/arvedeploy/arvedeploy/internal/models"
	"github.com/arvedeploy/arvedeploy/internal/rbac"
	"github.com/arvedeploy/arvedeploy/internal/runtime"
	"github.com/arvedeploy/arvedeploy/internal/toolchain"
)

// projectDatabaseProvisioned reports whether the project's runtime
// DB_DATABASE is the database ARVEDEPLOY creates for it (arv_<key>), so a
// second request does not reset a password that is in use. Names starting
// with ARVEDEPLOY_ are reserved by the runtime, so no marker variable is
// stored; DB_DATABASE is written last and completes the set.
func (s *Server) projectDatabaseProvisioned(ctx context.Context, projectID string) (bool, error) {
	vars, err := s.Store.ListEnvVars(ctx, projectID)
	if err != nil {
		return false, err
	}
	for _, v := range vars {
		if v.Key != "DB_DATABASE" || v.Scope != "runtime" {
			continue
		}
		plain, err := crypto.DecryptAESGCM(s.MasterKey, v.Ciphertext)
		if err != nil {
			return false, err
		}
		return string(plain) == "arv_"+dbName(projectID), nil
	}
	return false, nil
}

func (s *Server) handleGetProjectDatabase(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.authorize(r, rbac.PermProjectRead, id); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	ok, err := s.projectDatabaseProvisioned(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project environment")
		return
	}
	status := "none"
	if ok {
		status = "ready"
	} else if s.Toolchains != nil {
		if list, err := s.Toolchains.Status(r.Context()); err == nil {
			for _, t := range list {
				if t.Name == "mariadb" && t.State == "installing" {
					status = "installing"
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": status, "database": "arv_" + dbName(id)})
}

func dbName(projectID string) string {
	key := runtime.AppKey(projectID)
	out := make([]byte, 0, len(key))
	for i := 0; i < len(key); i++ {
		if key[i] == '-' {
			out = append(out, '_')
		} else {
			out = append(out, key[i])
		}
	}
	return string(out)
}

// handleProvisionDatabase creates a MariaDB database and user for the project
// and stores the connection as encrypted runtime environment variables
// (DB_CONNECTION, DB_HOST, DB_PORT, DB_DATABASE, DB_USERNAME, DB_PASSWORD).
// When MariaDB is not installed yet it starts the install and answers 202;
// the client calls again once it is ready. Redeploy to apply the variables.
func (s *Server) handleProvisionDatabase(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	actorID, err := s.authorize(r, rbac.PermEnvManage, id)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if _, err := s.Store.GetProject(r.Context(), id); err != nil {
		writeError(w, http.StatusNotFound, "project not found")
		return
	}
	if s.Toolchains == nil {
		writeError(w, http.StatusNotImplemented, "database provisioning is not available on this server")
		return
	}
	if ok, err := s.projectDatabaseProvisioned(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read project environment")
		return
	} else if ok {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ready", "database": "arv_" + dbName(id)})
		return
	}

	startInstall := func() {
		if err := s.Toolchains.Install("mariadb"); err != nil && !errors.Is(err, toolchain.ErrBusy) {
			writeError(w, http.StatusInternalServerError, "could not start the MariaDB install")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing"})
	}
	ready, err := s.Toolchains.DatabaseServerReady(r.Context())
	if err != nil {
		s.Logger.Warn("database server status failed", "error", err)
		writeError(w, http.StatusBadGateway, "could not read database server status")
		return
	}
	if !ready {
		startInstall()
		return
	}
	creds, err := s.Toolchains.CreateDatabase(r.Context(), runtime.AppKey(id))
	if errors.Is(err, toolchain.ErrDatabaseServerMissing) {
		startInstall()
		return
	}
	if err != nil {
		s.Logger.Error("create project database failed", "project", id, "error", err)
		writeError(w, http.StatusBadGateway, "could not create the database")
		return
	}
	values := []struct{ key, value string }{
		{"DB_CONNECTION", "mysql"},
		{"DB_HOST", creds.Host},
		{"DB_PORT", strconv.Itoa(creds.Port)},
		{"DB_USERNAME", creds.Username},
		{"DB_PASSWORD", creds.Password},
		// Written last: it marks the set above as complete.
		{"DB_DATABASE", creds.Database},
	}
	now := time.Now().UTC()
	for _, v := range values {
		ct, err := crypto.EncryptAESGCM(s.MasterKey, []byte(v.value))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "encryption failed")
			return
		}
		evID, _ := crypto.RandomHex(8)
		if err := s.Store.UpsertEnvVar(r.Context(), &models.EnvVar{
			ID: "env_" + evID, ProjectID: id, Key: v.key, Scope: "runtime",
			Ciphertext: ct, KeyVersion: 1, MaskedVal: crypto.MaskSecret(v.value), UpdatedAt: now,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to save database variables")
			return
		}
	}
	audID, _ := crypto.RandomHex(8)
	_ = s.Store.RecordAudit(r.Context(), &models.AuditLog{
		ID: "aud_" + audID, ActorID: actorID, Action: "database.create",
		ResourceType: "project", ResourceID: id,
		MetadataJSON: fmt.Sprintf(`{"database":%q}`, creds.Database), CreatedAt: now,
	})
	writeJSON(w, http.StatusCreated, map[string]string{
		"status": "ready", "database": creds.Database, "username": creds.Username, "host": creds.Host,
	})
}
