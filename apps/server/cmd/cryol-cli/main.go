package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"log/slog"
	"os"
	"os/signal"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cryol/cryol-asset-management/apps/server/internal/auth"
	"github.com/cryol/cryol-asset-management/apps/server/internal/config"
	"github.com/cryol/cryol-asset-management/apps/server/internal/database"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/term"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Error("command failed", "error", err)
		os.Exit(1)
	}
	log.Info("database command succeeded", "command", os.Args[1])
}

func run(ctx context.Context, args []string) error {
	if len(args) == 2 && args[0] == "hash-secret-file" {
		info, err := os.Lstat(args[1])
		if err != nil || !info.Mode().IsRegular() || info.Size() > 72 {
			return errors.New("secret must be a regular file of at most 72 bytes")
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
			return errors.New("secret file must be private")
		}
		secret, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		defer clear(secret)
		hash, err := bcrypt.GenerateFromPassword(secret, bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		fmt.Println(string(hash))
		return nil
	}
	if len(args) > 0 && args[0] == "setup" {
		return runSetup(ctx, args[1:])
	}
	if len(args) > 0 && args[0] == "organization-create" {
		return createOrganization(ctx, args[1:])
	}
	fileBootstrap := len(args) == 3 && args[0] == "bootstrap-admin-file"
	configureInstallation := len(args) == 2 && args[0] == "configure-installation"
	linkSSO := len(args) == 4 && args[0] == "link-oidc"
	if !configureInstallation && !fileBootstrap && !linkSSO && !(len(args) == 1 && (args[0] == "migrate" || args[0] == "schema-check")) && !(len(args) == 2 && (args[0] == "bootstrap-admin" || args[0] == "recover-admin")) {
		return errors.New("usage: cryol-cli setup [--write-env PATH] [--restore BACKUP] | migrate | schema-check | bootstrap-admin USERNAME | recover-admin USERNAME")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if id := os.Getenv("CRYOL_ORGANIZATION_ID"); id != "" && err == nil && args[0] != "migrate" {
		pool.Close()
		pool, err = database.OpenOrganization(ctx, cfg.DatabaseURL, id)
	}
	if err != nil {
		return err
	}
	defer pool.Close()
	if args[0] == "migrate" {
		return database.Migrate(ctx, pool)
	}
	if err := database.Check(ctx, pool); err != nil {
		return err
	}
	if linkSSO {
		return auth.LinkOIDC(ctx, pool, args[1], args[2], args[3])
	}
	if configureInstallation {
		info, err := os.Lstat(args[1])
		if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
			return errors.New("installation configuration must be a regular file of at most 64 KiB")
		}
		raw, err := os.ReadFile(args[1])
		if err != nil {
			return err
		}
		defer clear(raw)
		var input struct {
			OrganizationName string `json:"organizationName"`
		}
		if json.Unmarshal(raw, &input) != nil {
			return errors.New("invalid installation configuration")
		}
		name := strings.TrimSpace(input.OrganizationName)
		if name == "" {
			name = "Cryol organization"
		}
		if utf8.RuneCountInString(name) > 200 || strings.ContainsRune(name, 0) {
			return errors.New("organization name must be at most 200 characters")
		}
		return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "INSERT INTO organization_profile(name) VALUES($1) ON CONFLICT DO NOTHING", name); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "UPDATE organization SET name=(SELECT name FROM organization_profile WHERE singleton) WHERE id=cryol_organization_id() AND name='Default organization'")
			return err
		})
	}
	if fileBootstrap {
		info, err := os.Lstat(args[2])
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
			return errors.New("administrator password file must be a regular file of at most 1024 bytes")
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
			return errors.New("administrator password file must not be readable by other users")
		}
		password, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		defer clear(password)
		return auth.Bootstrap(ctx, pool, args[1], password)
	}
	if args[0] != "bootstrap-admin" && args[0] != "recover-admin" {
		return nil
	}
	password, err := readAdminPassword()
	if err != nil {
		return err
	}
	defer clear(password)
	if args[0] == "recover-admin" {
		return auth.RecoverAdministrator(ctx, pool, args[1], password)
	}
	return auth.Bootstrap(ctx, pool, args[1], password)
}

func readAdminPassword() ([]byte, error) {
	in := int(os.Stdin.Fd())
	if !term.IsTerminal(in) {
		return nil, errors.New("administrator password entry requires an interactive terminal")
	}
	fmt.Fprint(os.Stderr, "Administrator password: ")
	password, err := term.ReadPassword(in)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return nil, err
	}
	fmt.Fprint(os.Stderr, "Confirm password: ")
	confirmation, err := term.ReadPassword(in)
	fmt.Fprintln(os.Stderr)
	defer clear(confirmation)
	if err != nil {
		clear(password)
		return nil, err
	}
	if !bytes.Equal(password, confirmation) {
		clear(password)
		return nil, errors.New("passwords differ")
	}
	return password, nil
}

func createOrganization(ctx context.Context, args []string) error {
	if len(args) != 3 || !regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`).MatchString(args[0]) || args[0] == "default" || strings.TrimSpace(args[1]) == "" || len(args[1]) > 200 {
		return errors.New("usage: cryol-cli organization-create SLUG NAME ADMIN_USERNAME")
	}
	password, err := readAdminPassword()
	if err != nil {
		return err
	}
	defer clear(password)
	if !utf8.Valid(password) || utf8.RuneCount(password) < 15 || len(password) > 1024 {
		return errors.New("administrator password must contain at least 15 characters and at most 1024 bytes")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	root, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := database.Check(ctx, root); err != nil {
		return err
	}
	var id string
	if err := root.QueryRow(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
		return err
	}
	pool, err := database.OpenOrganization(ctx, cfg.DatabaseURL, id)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO organization(id,slug,name) VALUES($1,$2,$3)", id, args[0], strings.TrimSpace(args[1])); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO agent_policy DEFAULT VALUES"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO organization_profile(name) VALUES($1)", strings.TrimSpace(args[1]))
		return err
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Organization created: %s. Configure CRYOL_ORGANIZATIONS_FILE with this id and slug %s.\n", id, args[0])
	if err := auth.Bootstrap(ctx, pool, args[2], password); err != nil {
		return fmt.Errorf("organization created but administrator bootstrap failed; use CRYOL_ORGANIZATION_ID=%s to retry bootstrap-admin: %w", id, err)
	}
	return nil
}
