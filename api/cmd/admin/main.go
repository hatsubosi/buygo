// Command admin runs maintenance tasks on the host, straight against the
// database.
//
//	admin promote <user ID>              make the user a sysadmin
//	admin delete-user [<user ID>... | -] delete the users again, as they did themselves
//	admin check-config                   check the settings the server needs, start nothing
//	admin prune-images [--apply] [--last-backup <RFC 3339>] [--max-move N]
//	                                     report, and with --apply remove, pictures no row refers to
//	admin make-previews [--apply]        report, and with --apply make, the JPEG copies of covers that have none
//
// prune-images (prune_images.go) reports on standard error and prints nothing
// on standard output. Without --apply it changes nothing. It exits 1 when it
// refused to run, stopped, or could not process something. make-previews
// (make_previews.go) reports and exits in the same way.
//
// The first sysadmin has to come from here: the API only lets an existing
// sysadmin change roles, and no HTTP route does this (AU-10). The user ID is
// shown on the user's own profile page. The command reads the same DB_*
// environment variables as cmd/migrate.
//
// check-config reads the same settings, from the same environment, as the
// server (cmd/internal/settings, the one function both call) and prints
// "settings ok" with a summary, or every problem it finds, one per line, and
// exits non-zero. It opens no database or network connection, reads no .env
// file and starts nothing; deploy/deploy.sh runs it in the new image before it
// changes anything. A message names the setting, never a secret's value. It
// cannot know whether a well-formed secret is the right one.
//
// delete-user is for after a restore from a backup: someone who deleted their
// account since the backup was made is back, and this deletes them again
// (AU-20). It applies the deletion the user's own request would, by the same
// service, with the same refusals; there is no way past them. With no ID, or
// a single "-", the IDs are read from standard input, one per line. It
// prints one line per ID and exits non-zero unless every one ended deleted or
// already deleted.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

const usage = "usage: admin promote <user ID> | admin delete-user [<user ID>... | -] | admin check-config | admin prune-images [--apply] [--last-backup <time>] [--max-move N] | admin make-previews [--apply]"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := runAll(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		var wrong *settingsError
		if errors.As(err, &wrong) {
			// The problems are already printed, one per line.
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		slog.Error("admin failed", "error", err)
		os.Exit(1)
	}
}

// runAll checks the arguments before it touches the database, then connects
// with the DB_* variables.
func runAll(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if err := checkArgs(args); err != nil {
		return err
	}
	if args[0] == "check-config" {
		// Before .env and the database: it must not need either.
		return checkConfig(os.Getenv, stdout)
	}
	_ = godotenv.Load()
	cfg, err := dbConfigFromEnv()
	if err != nil {
		return err
	}
	if args[0] == "prune-images" || args[0] == "make-previews" {
		database, err := openPruneDB(cfg)
		if err != nil {
			return err
		}
		pool, err := database.DB()
		if err != nil {
			return err
		}
		defer pool.Close()
		if args[0] == "make-previews" {
			return makePreviews(ctx, database, os.Getenv, time.Now, args, stderr)
		}
		return pruneImages(ctx, database, os.Getenv, time.Now, args, stderr)
	}
	cfg.LogLevel, err = db.LogLevelFromEnv()
	if err != nil {
		return err
	}
	gormDB, err := db.Connect(cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	return run(ctx, gormDB, args, stdin, stdout)
}

func checkArgs(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	switch args[0] {
	case "delete-user":
		if slices.Contains(args[1:], "-") && len(args) != 2 {
			return fmt.Errorf("\"-\" (IDs from standard input) stands alone; %s", usage)
		}
		return nil // each ID is checked as it is read: a bad one is one line of output
	case "check-config":
		if len(args) != 1 {
			return errors.New("check-config takes no arguments; " + usage)
		}
		return nil
	case "prune-images":
		_, err := parsePruneArgs(args[1:])
		return err
	case "make-previews":
		_, err := parsePreviewArgs(args[1:])
		return err
	case "promote":
	default:
		return fmt.Errorf("unknown command %q; %s", args[0], usage)
	}
	if len(args) != 2 {
		return errors.New(usage)
	}
	if _, err := uuid.Parse(args[1]); err != nil || len(args[1]) != 36 {
		return fmt.Errorf("%q is not a user ID (a uuid)", args[1])
	}
	return nil
}

// run executes one command against database. It prints only after the change
// is written, and prints no secrets: the ID and display name of the user
// (promote), only the ID (delete-user).
func run(ctx context.Context, database *gorm.DB, args []string, stdin io.Reader, stdout io.Writer) error {
	if err := checkArgs(args); err != nil {
		return err
	}
	if args[0] == "check-config" {
		return checkConfig(os.Getenv, stdout)
	}
	if args[0] == "delete-user" {
		return deleteUsers(ctx, database, args[1:], stdin, stdout)
	}
	id := strings.ToLower(args[1])
	repo := postgres.NewUserRepository(database)
	u, err := repo.GetByID(ctx, id)
	if errors.Is(err, user.ErrNotFound) {
		return fmt.Errorf("no user with ID %s", id)
	}
	if err != nil {
		return err
	}
	if err := repo.SetRole(ctx, id, user.RoleSysAdmin); err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return fmt.Errorf("no user with ID %s", id)
		}
		return err
	}
	// %q: the display name is user-chosen text, and must not carry control
	// characters into the operator's terminal.
	_, err = fmt.Fprintf(stdout, "promoted %s (%q) to sysadmin\n", id, u.DisplayName)
	return err
}

// settingsError says that check-config found problems.
type settingsError struct{ count int }

func (e *settingsError) Error() string {
	if e.count == 1 {
		return "1 setting is wrong; the server would not start with it"
	}
	return fmt.Sprintf("%d settings are wrong; the server would not start with them", e.count)
}

// checkConfig runs the settings check the server runs at start-up and prints
// the outcome: "settings ok" and what is on, or every problem, one line each.
func checkConfig(getenv func(string) string, stdout io.Writer) error {
	s, errs := settings.Load(getenv)
	if len(errs) > 0 {
		for _, err := range errs {
			if _, werr := fmt.Fprintln(stdout, err); werr != nil {
				return werr
			}
		}
		return &settingsError{count: len(errs)}
	}
	if _, err := fmt.Fprintln(stdout, "settings ok"); err != nil {
		return err
	}
	for _, line := range s.Summary() {
		if _, err := fmt.Fprintln(stdout, "  "+line); err != nil {
			return err
		}
	}
	return nil
}

// userIDs are the IDs to act on: the arguments, or the lines of stdin when
// there are none or only "-". Blank lines are ignored.
func userIDs(args []string, stdin io.Reader) ([]string, error) {
	if len(args) > 0 && !(len(args) == 1 && args[0] == "-") {
		return args, nil
	}
	var ids []string
	sc := bufio.NewScanner(stdin)
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			ids = append(ids, line)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read user IDs: %w", err)
	}
	if len(ids) == 0 {
		return nil, errors.New("no user IDs given; " + usage)
	}
	return ids, nil
}

// deleteUsers deletes each user in a transaction of its own and prints one
// line for it: "<ID>: deleted", "<ID>: already deleted", "<ID>: refused: ...",
// "<ID>: not found", "<ID>: not a valid ID" or "<ID>: failed". It goes on
// after a failure, and returns an error if any ID did not end deleted or
// already deleted. The lines carry the ID and the IDs of what is in the way,
// never a name, an e-mail or a title.
func deleteUsers(ctx context.Context, database *gorm.DB, args []string, stdin io.Reader, stdout io.Writer) error {
	ids, err := userIDs(args, stdin)
	if err != nil {
		return err
	}
	accounts := service.NewAccountService(postgres.NewAccountRepository(database), time.Now)
	notDeleted := 0
	for _, raw := range ids {
		line, ok := deleteOne(ctx, accounts, raw)
		if !ok {
			notDeleted++
		}
		if _, err := fmt.Fprintln(stdout, line); err != nil {
			return err
		}
	}
	if notDeleted > 0 {
		return fmt.Errorf("%d of %d users were not deleted", notDeleted, len(ids))
	}
	return nil
}

func deleteOne(ctx context.Context, accounts *service.AccountService, raw string) (line string, ok bool) {
	if _, err := uuid.Parse(raw); err != nil || len(raw) != 36 {
		// %q: whatever was typed must not carry control characters into the terminal.
		return fmt.Sprintf("%q: not a valid ID", raw), false
	}
	id := strings.ToLower(raw)
	err := accounts.DeleteForOperator(ctx, id)
	var blocked *service.DeletionBlockedError
	switch {
	case err == nil:
		return id + ": deleted", true
	case errors.Is(err, service.ErrAlreadyDeleted):
		return id + ": already deleted", true
	case errors.Is(err, service.ErrNotFound):
		return id + ": not found", false
	case errors.As(err, &blocked):
		return id + ": refused: " + describeBlockers(blocked.Blockers), false
	case errors.Is(err, service.ErrPermissionDenied):
		return id + ": refused: 帳號停權中，不能刪除", false
	default:
		slog.Error("delete-user failed", "user", id, "error", err)
		return id + ": failed (see the error log; running it again is safe)", false
	}
}

// describeBlockers says what stands in the way in the words the delete page
// uses for it, with the ID of the group buy or event.
func describeBlockers(bs []account.Blocker) string {
	parts := make([]string, 0, len(bs))
	for _, b := range bs {
		var what string
		switch b.Kind {
		case account.Sysadmin:
			what = "是系統管理員，要先請另一位系統管理員改掉角色"
		case account.OrderNotReceived:
			what = "訂單還有商品沒取貨"
		case account.OrderNotPaid:
			what = "訂單還沒付清，或付款還沒確認"
		case account.RegistrationNotEnded:
			what = "報名的活動還沒結束"
		case account.GroupBuyNotArchived:
			what = "開的團購還沒封存"
		case account.EventNotArchived:
			what = "開的活動還沒封存"
		default:
			what = "還有事情沒有處理完"
		}
		switch {
		case b.GroupBuyID != "":
			what += " (group buy " + b.GroupBuyID + ")"
		case b.EventID != "":
			what += " (event " + b.EventID + ")"
		}
		parts = append(parts, what)
	}
	return strings.Join(parts, "; ")
}

// dbConfigFromEnv reads the same DB_* variables as cmd/server and cmd/migrate,
// with the same defaults; DB_PASSWORD has no fallback.
func dbConfigFromEnv() (db.Config, error) {
	password := os.Getenv("DB_PASSWORD")
	if password == "" {
		return db.Config{}, errors.New("DB_PASSWORD is not set")
	}
	return db.Config{
		Host:     envOrDefault("DB_HOST", "localhost"),
		Port:     envOrDefault("DB_PORT", "5432"),
		User:     envOrDefault("DB_USER", "buygo"),
		Password: password,
		DBName:   envOrDefault("DB_NAME", "buygo"),
		SSLMode:  envOrDefault("DB_SSLMODE", "disable"),
	}, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
