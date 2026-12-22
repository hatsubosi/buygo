package postgres

import (
	"bufio"
	"context"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func pictureKey(file string) string {
	return image.NewKey(image.PurposeCover, testid.ID("pic-owner"), testid.ID(file))
}

type pictureSeed struct {
	t        *testing.T
	db       *gorm.DB
	user, gb string
	product  string
}

func (s pictureSeed) exec(sql string, args ...any) {
	s.t.Helper()
	require.NoError(s.t, s.db.Exec(sql, args...).Error)
}

func newPictureSeed(t *testing.T) pictureSeed {
	s := pictureSeed{t: t, db: pgtest.New(t), user: testid.ID("pic-user"), gb: testid.ID("pic-gb"), product: testid.ID("pic-p")}
	s.exec(`INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'u', 'user', now())`, s.user)
	s.exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 't', 'JPY', 1)`, s.gb, s.user)
	s.exec(`INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'p', 1, 1)`, s.product, s.gb)
	return s
}

// check asks both the snapshot and the single-key question, which must agree.
func check(t *testing.T, repo *PictureRefRepository, key string, want bool, msg string) {
	t.Helper()
	ctx := context.Background()
	set, err := repo.Snapshot(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, set.Has(key), "snapshot: "+msg)
	got, err := repo.IsReferenced(ctx, key)
	require.NoError(t, err)
	assert.Equal(t, want, got, "single key: "+msg)
}

func TestPictureRefs_KeyColumns(t *testing.T) {
	s := newPictureSeed(t)
	repo := NewPictureRefRepository(s.db)
	set, err := repo.Snapshot(context.Background())
	require.NoError(t, err)
	assert.True(t, set.Empty(), "no picture key, no uuid in any text")

	// Keys that hold no uuid: only the equality with a key column finds them.
	keys := []string{"cover/a/1.webp", "product/a/2.webp", "spec/a/3.webp", "cover/a/4.webp"}
	s.exec(`UPDATE group_buys SET cover_image_key = ? WHERE id = ?`, keys[0], s.gb)
	s.exec(`UPDATE products SET image_key = ? WHERE id = ?`, keys[1], s.product)
	s.exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final, image_key) VALUES (?, ?, '', true, 1, ?)`, testid.ID("pic-s"), s.product, keys[2])
	s.exec(`INSERT INTO events (id, creator_id, title, status, start_time, end_time, cover_image_key) VALUES (?, ?, 'e', 'open', now(), now(), ?)`, testid.ID("pic-e"), s.user, keys[3])
	for _, k := range keys {
		check(t, repo, k, true, k)
	}
	check(t, repo, "cover/zzz/9.webp", false, "no row names it")
}

func TestPictureRefs_FileUUIDInAnyTextColumnIsReferenced(t *testing.T) {
	s := newPictureSeed(t)
	repo := NewPictureRefRepository(s.db)
	upper := func(k string) string { return strings.ToUpper(k) }
	cases := []struct {
		name, key string
		write     func(key string)
	}{
		{"another host", pictureKey("k1"), func(k string) {
			s.exec(`UPDATE products SET external_image_url = ? WHERE id = ?`, "https://other.example/"+k+"?v=1", s.product)
		}},
		{"percent-encoded", pictureKey("k2"), func(k string) {
			s.exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final, external_image_url) VALUES (?, ?, 'y', false, 1, ?)`,
				testid.ID("pic-enc"), s.product, "http://img.localhost/"+url.PathEscape(k))
		}},
		{"a description, upper case", pictureKey("k3"), func(k string) {
			s.exec(`UPDATE group_buys SET description = ? WHERE id = ?`, "see "+upper(k), s.gb)
		}},
		{"jsonb", pictureKey("k4"), func(k string) {
			s.exec(`UPDATE group_buys SET organizer_contacts = jsonb_build_array(jsonb_build_object('handle', ?::text)) WHERE id = ?`, k, s.gb)
		}},
		{"a text array", pictureKey("k5"), func(k string) {
			s.exec(`INSERT INTO spec_templates (id, name, spec_names) VALUES (?, 'n', ARRAY['a', ?]::text[])`,
				testid.ID("pic-t"), k)
		}},
		{"only the file uuid", pictureKey("k6"), func(k string) {
			s.exec(`UPDATE products SET description = ? WHERE id = ?`, image.FileID(k), s.product)
		}},
	}
	for _, c := range cases {
		check(t, repo, c.key, false, c.name+": before")
	}
	for _, c := range cases {
		c.write(c.key)
	}
	for _, c := range cases {
		check(t, repo, c.key, true, c.name)
	}
	check(t, repo, pictureKey("never"), false, "written nowhere")

	// A column added later is read without anyone listing it.
	s.exec(`ALTER TABLE products ADD COLUMN banner varchar(200)`)
	t.Cleanup(func() { s.exec(`ALTER TABLE products DROP COLUMN banner`) })
	s.exec(`UPDATE products SET banner = ?`, pictureKey("k7"))
	check(t, repo, pictureKey("k7"), true, "a new column")
}

func TestPictureRefs_Lock(t *testing.T) {
	repo := NewPictureRefRepository(pgtest.New(t))
	ctx := context.Background()
	release, ok, err := repo.Lock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	_, second, err := repo.Lock(ctx)
	require.NoError(t, err)
	assert.False(t, second, "one holder at a time")
	release()
	release, ok, err = repo.Lock(ctx)
	require.NoError(t, err)
	assert.True(t, ok, "free again")
	release()
}

// The key columns listed in the code and those docs/schema.sql declares are
// the same.
func TestPictureRefs_ColumnListMatchesSchemaDoc(t *testing.T) {
	f, err := os.Open("../../../../../docs/schema.sql")
	require.NoError(t, err)
	defer f.Close()

	create := regexp.MustCompile(`^CREATE TABLE (\w+) \(`)
	col := regexp.MustCompile(`^\s+(\w*image_key\w*)\s`)
	var found []string
	table := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if m := create.FindStringSubmatch(line); m != nil {
			table = m[1]
			continue
		}
		if strings.HasPrefix(line, ");") {
			table = ""
		}
		if m := col.FindStringSubmatch(line); m != nil && table != "" {
			found = append(found, table+"."+m[1])
		}
	}
	require.NoError(t, sc.Err())
	var listed []string
	for _, c := range imageKeyColumns {
		listed = append(listed, c.table+"."+c.column)
	}
	slices.Sort(found)
	slices.Sort(listed)
	assert.NotEmpty(t, found)
	assert.Equal(t, found, listed, "docs/schema.sql and the list name the same picture key columns")
}
