package postgres

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
)

// pictureColumn is one column a picture can be referenced from, as SQL
// identifiers.
type pictureColumn struct{ table, column string }

// imageKeyColumns is every column that holds a picture's object key
// (docs/schema.sql).
var imageKeyColumns = []pictureColumn{
	{"group_buys", "cover_image_key"},
	{"products", "image_key"},
	{"product_specs", "image_key"},
	{"events", "cover_image_key"},
}

// pruneLockKey is the advisory lock a run of admin prune-images or
// make-previews holds; the number means nothing beyond that.
const pruneLockKey int64 = 7_309_150_214_001

// unlockTimeout bounds giving the lock back.
const unlockTimeout = 5 * time.Second

// PictureRefRepository answers what rows refer to which pictures, for the
// command that deletes pictures nothing refers to (UP-05); picture_copies.go
// adds what make-previews asks and writes. The rule, the
// same for the whole set and for one key: a key column holds the key, or the
// key's file uuid is written, whatever its case, in any text, varchar or
// jsonb column (arrays included) of the current schema.
type PictureRefRepository struct {
	db *gorm.DB
	// locked is db on the connection that holds the lock, between Lock and
	// its release.
	locked *gorm.DB
}

// NewPictureRefRepository gives a repository over db.
func NewPictureRefRepository(db *gorm.DB) *PictureRefRepository {
	return &PictureRefRepository{db: db}
}

// textColumns lists the columns that can hold written text, read from the
// database itself so that a column added later is not missed.
func textColumns(tx *gorm.DB) ([]pictureColumn, error) {
	var found []struct{ TableIdent, ColumnIdent string }
	err := tx.Raw(`SELECT quote_ident(table_name) AS table_ident, quote_ident(column_name) AS column_ident
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name <> 'goose_db_version'
		AND udt_name IN ('text', 'varchar', 'bpchar', 'citext', 'json', 'jsonb',
			'_text', '_varchar', '_bpchar', '_citext', '_json', '_jsonb')
		ORDER BY 1, 2`).Scan(&found).Error
	if err != nil {
		return nil, err
	}
	columns := make([]pictureColumn, len(found))
	for i, f := range found {
		columns[i] = pictureColumn{f.TableIdent, f.ColumnIdent}
	}
	return columns, nil
}

// Snapshot reads every reference in one REPEATABLE READ, read-only
// transaction, so a picture that moves from one column to another while it
// reads is not lost between them.
func (r *PictureRefRepository) Snapshot(ctx context.Context) (*image.References, error) {
	refs := image.NewReferences()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, c := range imageKeyColumns {
			var keys []string
			if err := tx.Raw("SELECT " + c.column + " FROM " + c.table + " WHERE " + c.column + " <> ''").Scan(&keys).Error; err != nil {
				return err
			}
			for _, k := range keys {
				refs.AddKey(k)
			}
		}
		columns, err := textColumns(tx)
		if err != nil {
			return err
		}
		for _, c := range columns {
			// Every uuid has a hyphen; the rest is left where it is.
			if err := eachText(tx, "SELECT "+c.column+"::text FROM "+c.table+" WHERE strpos("+c.column+"::text, '-') > 0", refs.AddText); err != nil {
				return err
			}
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	return refs, nil
}

// eachText gives f the rows of a one-column query one at a time.
func eachText(tx *gorm.DB, query string, f func(string)) (err error) {
	rows, err := tx.Raw(query).Rows()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := rows.Close(); err == nil {
			err = cerr
		}
	}()
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			return err
		}
		f(text)
	}
	return rows.Err()
}

// IsReferenced asks about one key, right before or after something is done
// to it, in one statement and so of one snapshot. While the lock is held it
// asks on the lock's connection: when that is gone, and the lock with it, the
// question fails and the run stops.
func (r *PictureRefRepository) IsReferenced(ctx context.Context, key string) (bool, error) {
	db := r.db
	if r.locked != nil {
		db = r.locked
	}
	db = db.WithContext(ctx)
	columns, err := textColumns(db)
	if err != nil {
		return false, err
	}
	parts := make([]string, 0, len(imageKeyColumns)+len(columns))
	for _, c := range imageKeyColumns {
		parts = append(parts, "SELECT 1 FROM "+c.table+" WHERE "+c.column+" = @key")
	}
	for _, c := range columns {
		parts = append(parts, "SELECT 1 FROM "+c.table+" WHERE strpos(lower("+c.column+"::text), @id) > 0")
	}
	var found bool
	err = db.Raw("SELECT EXISTS ("+strings.Join(parts, " UNION ALL ")+")",
		map[string]any{"key": key, "id": image.FileID(key)}).Scan(&found).Error
	return found, err
}

// Lock takes the advisory lock that lets one run at a time work on the
// pictures, on a connection of its own that holds it until release. ok is
// false when someone else holds it.
func (r *PictureRefRepository) Lock(ctx context.Context) (release func(), ok bool, err error) {
	sqlDB, err := r.db.DB()
	if err != nil {
		return nil, false, err
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", pruneLockKey).Scan(&ok); err != nil || !ok {
		_ = conn.Close()
		return nil, false, err
	}
	r.locked = r.db.Session(&gorm.Session{NewDB: true, Context: ctx})
	r.locked.Statement.ConnPool = conn
	return func() {
		r.locked = nil
		// Unlocking must happen even when the run's context is over; if it
		// cannot, the lock goes with the connection when the process ends.
		// A database that no longer answers must not keep the command from
		// exiting.
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", pruneLockKey)
		_ = conn.Close()
	}, true, nil
}
