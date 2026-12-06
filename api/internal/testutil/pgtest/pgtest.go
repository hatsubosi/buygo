// Package pgtest gives tests a real PostgreSQL 18 database.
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

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
)

const (
	image = "postgres:18-alpine"
	// maxOpenConns leaves room for concurrency tests (A-12) that open many
	// connections at once; PostgreSQL's default max_connections is 100.
	maxOpenConns = 25
	// gooseVersionTable is goose's bookkeeping table. Truncating it would make
	// the next migration run think no table exists yet.
	gooseVersionTable = "goose_db_version"
)

var shared *gorm.DB

// Main starts the package's PostgreSQL container, creates the tables, runs the
// package's tests and removes the container. If the container cannot start
// (for example Docker is not running), it prints why and exits non-zero, so
// the package fails instead of panicking or silently skipping.
func Main(m *testing.M) {
	os.Exit(run(m))
}

func run(m *testing.M) int {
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

	if err := checkExplicitDockerHost(ctx); err != nil {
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

	if err := createTables(db); err != nil {
		return ctr, nil, fmt.Errorf("create tables: %w", err)
	}
	return ctr, db, nil
}

// checkExplicitDockerHost fails when DOCKER_HOST is set but nothing answers
// there. testcontainers would otherwise fall back to the default socket and
// quietly use a different daemon than the one asked for.
func checkExplicitDockerHost(ctx context.Context) error {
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

// createTables uses the same AutoMigrate list as cmd/server for now.
// Work item 0-7 replaces this with the goose migrations.
func createTables(db *gorm.DB) error {
	return db.AutoMigrate(
		&model.User{},
		&model.GroupBuy{},
		&model.Product{},
		&model.ProductSpec{},
		&model.Order{},
		&model.OrderItem{},
		&model.Event{},
		&model.EventItem{},
		&model.Registration{},
		&model.RegistrationItem{},
		&model.Category{},
		&model.DiscountRule{},
		&model.PriceTemplate{},
	)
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
