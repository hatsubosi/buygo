// Package pgtest gives tests a real PostgreSQL 19 database.
//
// Each test package gets its own container: call Main from the package's
// TestMain, then New at the start of every test. Tests in one package share the
// database, so they must not call t.Parallel(); concurrency tests start their
// own goroutines inside a single test.
//
//	func TestMain(m *testing.M) { pgtest.Main(m) }
//
//	func TestSomething(t *testing.T) {
//		db := pgtest.New(t)
//		...
//	}
package pgtest

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	dockerclient "github.com/docker/docker/client"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/migrations"
)

const (
	image = "postgres:19-alpine"
	// maxOpenConns leaves room for concurrency tests (A-12) that open many
	// connections at once; PostgreSQL's default max_connections is 100.
	maxOpenConns = 25
	// gooseVersionTable is goose's bookkeeping table. Truncating it would make
	// a later migration run think no table exists yet.
	gooseVersionTable = "goose_db_version"
)

var shared *gorm.DB

// Main starts the package's PostgreSQL container, creates the tables, runs the
// package's tests and removes the container. If the container cannot start
// (for example Docker is not running), it prints why and exits non-zero, so
// the package fails instead of panicking or silently skipping.
func Main(m *testing.M) {
	os.Exit(Run(m))
}

// Run is Main without the exit, for a TestMain that starts other
// containers too (see s3test.Wrap). It returns the exit code.
func Run(m *testing.M) int {
	ctx := context.Background()

	ctr, db, err := start(ctx)
	if ctr != nil {
		defer func() {
			if termErr := ctr.Terminate(context.Background()); termErr != nil {
				fmt.Fprintf(os.Stderr, "pgtest: removing the PostgreSQL container failed: %v\n", termErr)
			}
		}()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "\npgtest: cannot start the test database: %v\n"+
			"pgtest: these tests need Docker. Start Docker (or point DOCKER_HOST at a running daemon) and run the tests again.\n\n", err)
		return 1
	}

	shared = db
	return m.Run()
}

// start launches the container and opens a connection. testcontainers panics
// when it cannot find a Docker host, so the panic is turned into an error.
func start(ctx context.Context) (ctr *tcpostgres.PostgresContainer, db *gorm.DB, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("docker is unavailable: %v", r)
		}
	}()

	if err := CheckDockerHost(ctx); err != nil {
		return nil, nil, err
	}

	ctr, err = tcpostgres.Run(ctx, image,
		tcpostgres.WithDatabase("buygo_test"),
		tcpostgres.WithUsername("buygo"),
		tcpostgres.WithPassword("buygo"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return ctr, nil, fmt.Errorf("start %s container: %w", image, err)
	}

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return ctr, nil, fmt.Errorf("read connection string: %w", err)
	}
	// An address in place of the name, so that a connection is dialled without
	// a lookup: on macOS, of two lookups of "localhost" started at the same
	// moment, one was seen to wait for the resolver's five-second timeout.
	dsn = strings.Replace(dsn, "@localhost:", "@127.0.0.1:", 1)

	db, err = gorm.Open(gormpostgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return ctr, nil, fmt.Errorf("connect: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return ctr, nil, fmt.Errorf("get *sql.DB: %w", err)
	}
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxOpenConns)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if err := createTables(ctx, db); err != nil {
		return ctr, nil, fmt.Errorf("create tables: %w", err)
	}
	return ctr, db, nil
}

// CheckDockerHost fails when DOCKER_HOST is set but nothing answers
// there. testcontainers would otherwise fall back to the default socket and
// quietly use a different daemon than the one asked for.
func CheckDockerHost(ctx context.Context) error {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		return nil
	}
	cli, err := dockerclient.NewClientWithOpts(dockerclient.FromEnv, dockerclient.WithAPIVersionNegotiation())
	if err != nil {
		return fmt.Errorf("DOCKER_HOST=%s: %w", host, err)
	}
	defer cli.Close()

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := cli.Ping(pingCtx); err != nil {
		return fmt.Errorf("docker is unavailable at DOCKER_HOST=%s: %w", host, err)
	}
	return nil
}

// createTables builds the schema by running the embedded migrations, the
// same way cmd/migrate does before a deployment.
func createTables(ctx context.Context, db *gorm.DB) error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return migrations.Up(ctx, sqlDB)
}

// New returns the package's database with every table emptied, so each test
// starts clean. Call it at the start of each test; it needs Main in TestMain.
func New(t testing.TB) *gorm.DB {
	t.Helper()
	if shared == nil {
		t.Fatal("pgtest: no database; call pgtest.Main(m) from this package's TestMain")
	}
	if err := truncateAll(shared); err != nil {
		t.Fatalf("pgtest: emptying tables: %v", err)
	}
	return shared
}

// truncateAll empties every table in the current schema except goose's
// version table, and resets their sequences.
func truncateAll(db *gorm.DB) error {
	var tables []string
	if err := db.Raw(
		`SELECT quote_ident(tablename) FROM pg_tables
		 WHERE schemaname = current_schema() AND tablename <> ?
		 ORDER BY tablename`, gooseVersionTable,
	).Scan(&tables).Error; err != nil {
		return err
	}
	if len(tables) == 0 {
		return nil
	}
	return db.Exec("TRUNCATE TABLE " + strings.Join(tables, ", ") + " RESTART IDENTITY CASCADE").Error
}
