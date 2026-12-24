package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func intp(n int) *int { return &n }

// matcha is a valid product input with no specs: 300 JPY at the group buy's
// 0.23, rounded up, is 69.
func matcha() service.ProductInput {
	return service.ProductInput{Name: "抹茶", PriceOriginal: "300"}
}

func withProduct(change func(*service.ProductInput)) service.ProductInput {
	in := matcha()
	if change != nil {
		change(&in)
	}
	return in
}

func (e *lcEnv) addProduct(t *testing.T, gbID string, in service.ProductInput) *groupbuy.Product {
	t.Helper()
	p, err := e.svc.AddProduct(e.orgCtx, gbID, in)
	require.NoError(t, err)
	return p
}

// product reads one product back through GetGroupBuy, as its organizer.
func (e *lcEnv) product(t *testing.T, gbID, productID string) *groupbuy.Product {
	t.Helper()
	for _, p := range e.snapshot(t, gbID).Products {
		if p.ID == productID {
			return p
		}
	}
	t.Fatalf("product %s is not in group buy %s", productID, gbID)
	return nil
}

// specInputs sends every spec back as it is, the way the client does (A-1e).
func specInputs(p *groupbuy.Product) []service.SpecInput {
	var out []service.SpecInput
	for _, sp := range p.Specs {
		out = append(out, service.SpecInput{ID: sp.ID, Name: sp.Name, MaxQuantity: sp.MaxQuantity, PerPersonLimit: sp.PerPersonLimit})
	}
	return out
}

func specNames(p *groupbuy.Product) []string {
	var out []string
	for _, sp := range p.Specs {
		out = append(out, sp.Name)
	}
	return out
}

func specByName(t *testing.T, p *groupbuy.Product, name string) *groupbuy.ProductSpec {
	t.Helper()
	for _, sp := range p.Specs {
		if sp.Name == name {
			return sp
		}
	}
	t.Fatalf("product %s has no spec %q", p.Name, name)
	return nil
}

func (e *lcEnv) order(t *testing.T, name, gbID string, lines ...fixtures.OrderLine) {
	t.Helper()
	buyer := fixtures.User(t, e.db, "buyer-"+name, user.RoleUser)
	fixtures.Order(t, e.db, name, gbID, buyer.ID, lines...)
}

func TestRule_PR01_ProductWithoutSpecsGetsDefaultSpec(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)

	t.Run("no specs: one default spec with no limits", func(t *testing.T) {
		p := e.addProduct(t, id, matcha())
		require.Len(t, p.Specs, 1)
		sp := p.Specs[0]
		assert.Equal(t, "", sp.Name)
		assert.True(t, sp.IsDefault)
		assert.Nil(t, sp.MaxQuantity)
		assert.Nil(t, sp.PerPersonLimit)
		assert.NotEmpty(t, sp.ID)
		assert.EqualValues(t, 69, p.PriceFinal, "300 × 0.23 rounded up")
		assert.Equal(t, p, e.product(t, id, p.ID), "what AddProduct returns is what is stored")
	})

	t.Run("one spec with an empty name is the default spec, with its limits", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "", MaxQuantity: intp(5), PerPersonLimit: intp(2)}}
		}))
		require.Len(t, p.Specs, 1)
		assert.True(t, p.Specs[0].IsDefault)
		assert.Equal(t, intp(5), p.Specs[0].MaxQuantity)
		assert.Equal(t, intp(2), p.Specs[0].PerPersonLimit)
		assert.Equal(t, intp(5), p.Specs[0].Remaining())
	})

	t.Run("named specs keep the request's order and are not default", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: " 紅 "}, {Name: "藍", MaxQuantity: intp(0)}}
		}))
		assert.Equal(t, []string{"紅", "藍"}, specNames(p), "names are trimmed")
		for i, sp := range p.Specs {
			assert.False(t, sp.IsDefault)
			assert.Equal(t, i, sp.SortOrder)
		}
		assert.Equal(t, intp(0), specByName(t, p, "藍").MaxQuantity, "a cap of 0 is allowed")
	})

	t.Run("an unnamed spec among several is rejected", func(t *testing.T) {
		for _, specs := range [][]service.SpecInput{
			{{Name: "紅"}, {Name: ""}},
			{{Name: "紅"}, {Name: "  "}},
		} {
			_, err := e.svc.AddProduct(e.orgCtx, id, withProduct(func(in *service.ProductInput) { in.Specs = specs }))
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		}
	})

	t.Run("duplicate names after trimming are rejected", func(t *testing.T) {
		_, err := e.svc.AddProduct(e.orgCtx, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "紅"}, {Name: "紅 "}}
		}))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
	})

	t.Run("a new product goes last", func(t *testing.T) {
		products := e.snapshot(t, id).Products
		require.Len(t, products, 3)
		for i, p := range products {
			assert.Equal(t, i, p.SortOrder)
		}
	})
}

func TestAddProduct_FieldsAreChecked(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	bad := map[string]func(*service.ProductInput){
		"no name":                 func(in *service.ProductInput) { in.Name = "  " },
		"name over 100":           func(in *service.ProductInput) { in.Name = strings.Repeat("茶", 101) },
		"description over 5000":   func(in *service.ProductInput) { in.Description = strings.Repeat("茶", 5001) },
		"price with 3 decimals":   func(in *service.ProductInput) { in.PriceOriginal = "1458.123" },
		"price empty":             func(in *service.ProductInput) { in.PriceOriginal = "" },
		"price negative":          func(in *service.ProductInput) { in.PriceOriginal = "-1" },
		"rate zero":               func(in *service.ProductInput) { in.ExchangeRate = "0" },
		"rate with 7 decimals":    func(in *service.ProductInput) { in.ExchangeRate = "0.1234567" },
		"rounding method unknown": func(in *service.ProductInput) { in.Rounding = &groupbuy.RoundingConfig{Method: 9} },
		"rounding digit 5": func(in *service.ProductInput) {
			in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 5}
		},
		"spec name over 50": func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: strings.Repeat("紅", 51)}}
		},
		"negative cap":       func(in *service.ProductInput) { in.Specs = []service.SpecInput{{MaxQuantity: intp(-1)}} },
		"per-person limit 0": func(in *service.ProductInput) { in.Specs = []service.SpecInput{{PerPersonLimit: intp(0)}} },
		"a spec id on add":   func(in *service.ProductInput) { in.Specs = []service.SpecInput{{ID: uuid.NewString(), Name: "紅"}} },
		"someone else's image": func(in *service.ProductInput) {
			in.ImageKey = "product/" + e.stranger.ID + "/" + uuid.NewString() + ".jpg"
		},
		"a cover key as image": func(in *service.ProductInput) { in.ImageKey = "cover/" + e.org.ID + "/" + uuid.NewString() + ".jpg" },
		"spec image of another purpose": func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ImageKey: "product/" + e.org.ID + "/" + uuid.NewString() + ".png"}}
		},
	}
	for name, change := range bad {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.AddProduct(e.orgCtx, id, withProduct(change))
			if name == "a spec id on add" {
				require.ErrorIs(t, err, service.ErrNotFound, "an ID that is not a spec of this product (AZ-01)")
			} else {
				require.ErrorIs(t, err, service.ErrInvalidArgument)
			}
		})
	}
	assert.Empty(t, e.snapshot(t, id).Products, "nothing was stored")

	p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
		in.Description = "宇治抹茶"
		in.ImageKey = e.upload(t, image.PurposeProduct)
		in.ExchangeRate = "0.25"
		in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 1}
		in.SourceURL = "https://shop.example.jp/matcha"
		in.Specs = []service.SpecInput{{Name: "", ImageKey: e.upload(t, image.PurposeSpec),
			ExternalImageURL: "https://img.example.jp/a.png", SourceURL: "https://shop.example.jp/matcha?s=1"}}
	}))
	assert.EqualValues(t, 70, p.PriceFinal, "300 × 0.25 = 75, floored to tens")
	assert.Equal(t, p, e.product(t, id, p.ID), "every field is stored")
}

func TestRule_PR06_UpdateProductMatchesSpecsById(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	update := func(productID string, in service.ProductInput) (*groupbuy.Product, error) {
		return e.svc.UpdateProduct(e.orgCtx, productID, in, nil)
	}

	t.Run("empty specs keep the default spec untouched, even with order items", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{MaxQuantity: intp(5), PerPersonLimit: intp(2)}}
		}))
		def := p.Specs[0]
		e.order(t, "pr06-default", id, fixtures.OrderLine{ProductID: p.ID, SpecID: def.ID, Quantity: 1})

		got, err := update(p.ID, withProduct(func(in *service.ProductInput) { in.PriceOriginal = "400" }))
		require.NoError(t, err, "not blocked by PR-05: the default spec is not deleted")
		require.Len(t, got.Specs, 1)
		assert.Equal(t, def.ID, got.Specs[0].ID)
		assert.Equal(t, intp(5), got.Specs[0].MaxQuantity)
		assert.Equal(t, intp(2), got.Specs[0].PerPersonLimit)
		assert.EqualValues(t, 92, got.PriceFinal, "400 × 0.23 rounded up")
		assert.Equal(t, 1, got.Specs[0].OrderedQuantity)
	})

	t.Run("an unnamed spec without id maps to the existing default spec", func(t *testing.T) {
		p := e.addProduct(t, id, matcha())
		def := p.Specs[0]
		got, err := update(p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "", MaxQuantity: intp(8)}}
		}))
		require.NoError(t, err)
		require.Len(t, got.Specs, 1)
		assert.Equal(t, def.ID, got.Specs[0].ID)
		assert.Equal(t, intp(8), got.Specs[0].MaxQuantity)
	})

	t.Run("empty specs on a product with named specs are rejected", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "紅"}, {Name: "藍"}}
		}))
		_, err := update(p.ID, withProduct(func(in *service.ProductInput) { in.Name = "改名" }))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
		assert.Equal(t, p, e.product(t, id, p.ID))
	})

	t.Run("renaming the default spec keeps its id and makes it named", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{MaxQuantity: intp(3)}}
		}))
		def := p.Specs[0]
		got, err := update(p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ID: def.ID, Name: "紅", MaxQuantity: intp(3)}}
		}))
		require.NoError(t, err)
		require.Len(t, got.Specs, 1)
		assert.Equal(t, def.ID, got.Specs[0].ID)
		assert.Equal(t, "紅", got.Specs[0].Name)
		assert.False(t, got.Specs[0].IsDefault)
	})

	t.Run("with id updates, without id adds, missing deletes", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "紅"}, {Name: "藍"}, {Name: "綠"}}
		}))
		red, blue, green := specByName(t, p, "紅"), specByName(t, p, "藍"), specByName(t, p, "綠")
		got, err := update(p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{
				{Name: "黃"},
				{ID: blue.ID, Name: "深藍", MaxQuantity: intp(4)},
				{ID: red.ID, Name: "紅"},
			}
		}))
		require.NoError(t, err)
		assert.Equal(t, []string{"黃", "深藍", "紅"}, specNames(got), "in the request's order")
		assert.Equal(t, blue.ID, specByName(t, got, "深藍").ID)
		assert.Equal(t, intp(4), specByName(t, got, "深藍").MaxQuantity)
		assert.Equal(t, red.ID, specByName(t, got, "紅").ID)
		assert.NotContains(t, []string{red.ID, blue.ID, green.ID}, specByName(t, got, "黃").ID)
		var left int64
		require.NoError(t, e.db.Raw(`SELECT count(*) FROM product_specs WHERE id = ?`, green.ID).Scan(&left).Error)
		assert.Zero(t, left, "綠 is deleted")
		assert.Equal(t, got, e.product(t, id, p.ID))
	})

	t.Run("two specs may swap names", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{Name: "S"}, {Name: "M"}}
		}))
		s, m := specByName(t, p, "S"), specByName(t, p, "M")
		got, err := update(p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ID: s.ID, Name: "M"}, {ID: m.ID, Name: "S"}}
		}))
		require.NoError(t, err)
		assert.Equal(t, s.ID, specByName(t, got, "M").ID)
	})

	t.Run("an id that is not a spec of this product is NotFound", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) { in.Specs = []service.SpecInput{{Name: "紅"}} }))
		other := e.addProduct(t, id, withProduct(func(in *service.ProductInput) { in.Specs = []service.SpecInput{{Name: "藍"}} }))
		for _, foreign := range []string{other.Specs[0].ID, uuid.NewString()} {
			_, err := update(p.ID, withProduct(func(in *service.ProductInput) {
				in.Specs = []service.SpecInput{{ID: p.Specs[0].ID, Name: "紅"}, {ID: foreign, Name: "藍"}}
			}))
			require.ErrorIs(t, err, service.ErrNotFound)
		}
		assert.Equal(t, p, e.product(t, id, p.ID))
		assert.Equal(t, other, e.product(t, id, other.ID))
	})

	t.Run("the same id twice is rejected", func(t *testing.T) {
		p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) { in.Specs = []service.SpecInput{{Name: "紅"}} }))
		_, err := update(p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ID: p.Specs[0].ID, Name: "紅"}, {ID: p.Specs[0].ID, Name: "藍"}}
		}))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
	})

	t.Run("sort_order moves the product; unset keeps it", func(t *testing.T) {
		p := e.addProduct(t, id, matcha())
		got, err := e.svc.UpdateProduct(e.orgCtx, p.ID, matcha(), intp(-3))
		require.NoError(t, err)
		assert.Equal(t, -3, got.SortOrder)
		got, err = update(p.ID, matcha())
		require.NoError(t, err)
		assert.Equal(t, -3, got.SortOrder)
		assert.Equal(t, p.ID, e.snapshot(t, id).Products[0].ID, "first now")
	})
}

func TestRule_PR05_CannotDeleteReferencedProductOrSpec(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{Name: "紅"}, {Name: "藍"}}
	}))
	red, blue := specByName(t, p, "紅"), specByName(t, p, "藍")
	// Even a failed order item keeps its spec.
	e.order(t, "pr05", id, fixtures.OrderLine{ProductID: p.ID, SpecID: red.ID, Quantity: 1, Status: groupbuy.OrderItemStatusFailed})

	_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{ID: blue.ID, Name: "藍"}}
	}), nil)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "紅")
	assert.Equal(t, p, e.product(t, id, p.ID), "nothing changed")

	require.ErrorIs(t, e.svc.DeleteProduct(e.orgCtx, p.ID), service.ErrFailedPrecondition)
	assert.Equal(t, p, e.product(t, id, p.ID))

	// The spec nobody ordered may go.
	got, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{ID: red.ID, Name: "紅"}}
	}), nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"紅"}, specNames(got))

	// A product nobody ordered is deleted with its specs.
	free := e.addProduct(t, id, withProduct(func(in *service.ProductInput) { in.Specs = []service.SpecInput{{Name: "紅"}} }))
	require.NoError(t, e.svc.DeleteProduct(e.orgCtx, free.ID))
	var n int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM product_specs WHERE product_id = ?`, free.ID).Scan(&n).Error)
	assert.Zero(t, n)
	assert.Len(t, e.snapshot(t, id).Products, 1)
	require.ErrorIs(t, e.svc.DeleteProduct(e.orgCtx, free.ID), service.ErrNotFound, "already gone")
}

func TestRule_PR07_MaxQuantityNotBelowOrdered(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{Name: "紅", MaxQuantity: intp(10)}, {Name: "藍"}}
	}))
	red, blue := specByName(t, p, "紅"), specByName(t, p, "藍")
	e.order(t, "pr07-a", id,
		fixtures.OrderLine{ProductID: p.ID, SpecID: red.ID, Quantity: 2, Status: groupbuy.OrderItemStatusOrdered},
		fixtures.OrderLine{ProductID: p.ID, SpecID: red.ID, Quantity: 5, Status: groupbuy.OrderItemStatusFailed},
		fixtures.OrderLine{ProductID: p.ID, SpecID: blue.ID, Quantity: 4})
	e.order(t, "pr07-b", id, fixtures.OrderLine{ProductID: p.ID, SpecID: red.ID, Quantity: 1})

	read := e.product(t, id, p.ID)
	assert.Equal(t, 3, specByName(t, read, "紅").OrderedQuantity, "failed items do not count")
	assert.Equal(t, intp(7), specByName(t, read, "紅").Remaining())
	assert.Equal(t, 4, specByName(t, read, "藍").OrderedQuantity)
	assert.Nil(t, specByName(t, read, "藍").Remaining(), "unlimited")

	setCaps := func(redCap, blueCap *int) error {
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ID: red.ID, Name: "紅", MaxQuantity: redCap}, {ID: blue.ID, Name: "藍", MaxQuantity: blueCap}}
		}), nil)
		return err
	}
	err := setCaps(intp(2), nil)
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "3")
	require.ErrorIs(t, setCaps(nil, intp(3)), service.ErrFailedPrecondition, "a new cap on an unlimited spec counts too")
	require.NoError(t, setCaps(intp(3), intp(4)), "down to exactly what is ordered")
	assert.Equal(t, intp(0), specByName(t, e.product(t, id, p.ID), "紅").Remaining())
	require.NoError(t, setCaps(nil, nil), "back to unlimited")
}

// TestRule_PR07_CapWaitsForOrdersOnTheSpec holds the spec row the way an
// order write does (algorithms.md rule 1), adds an item, and only then lets
// go: UpdateProduct must wait for the lock and count that item.
func TestRule_PR07_CapWaitsForOrdersOnTheSpec(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	e := newLCEnv(t)
	id := e.create(t, nil)
	p := e.addProduct(t, id, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{MaxQuantity: intp(10)}}
	}))
	def := p.Specs[0]
	buyer := fixtures.User(t, e.db, "buyer-race", user.RoleUser)

	tx := e.db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec(`SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, def.ID).Error)

	done := make(chan error, 1)
	go func() {
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) {
			in.Specs = []service.SpecInput{{ID: def.ID, MaxQuantity: intp(1)}}
		}), nil)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("UpdateProduct did not wait for the spec lock: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	orderID := fixtures.ID("race-order")
	require.NoError(t, tx.Exec(`INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at)
		VALUES (?, ?, ?, 'line', 'race-handle', 'race-pickup-code-0123456789', now())`,
		orderID, id, buyer.ID).Error)
	require.NoError(t, tx.Exec(`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, status, ordered_at) VALUES (?, ?, ?, ?, 2, ?, now())`,
		fixtures.ID("race-item"), orderID, p.ID, def.ID, string(groupbuy.OrderItemStatusOrdered)).Error)
	require.NoError(t, tx.Commit().Error)

	require.ErrorIs(t, <-done, service.ErrFailedPrecondition, "2 were ordered while it waited")
	assert.Equal(t, intp(10), e.product(t, id, p.ID).Specs[0].MaxQuantity)
}

func TestRule_PR11_WholeOrderModeRejectsProductOverrides(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, func(in *service.GroupBuySettingsInput) { in.PricingMode = groupbuy.PricingModeWholeOrder })
	overrides := []func(*service.ProductInput){
		func(in *service.ProductInput) { in.ExchangeRate = "0.25" },
		func(in *service.ProductInput) {
			in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor}
		},
	}
	for _, o := range overrides {
		_, err := e.svc.AddProduct(e.orgCtx, id, withProduct(o))
		require.ErrorIs(t, err, service.ErrInvalidArgument)
	}
	p := e.addProduct(t, id, matcha())
	for _, o := range overrides {
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(o), nil)
		require.ErrorIs(t, err, service.ErrInvalidArgument)
	}
	// A rounding with no method is no override.
	_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) {
		in.Rounding = &groupbuy.RoundingConfig{}
	}), nil)
	require.NoError(t, err)
	assert.False(t, e.product(t, id, p.ID).Overrides())
}

func TestRule_UR01_ProductUrlFieldsValidated(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	p := e.addProduct(t, id, matcha())
	long := "https://example.com/" + strings.Repeat("a", 2000-len("https://example.com/")+1)
	fields := map[string]func(in *service.ProductInput, url string){
		"source_url":               func(in *service.ProductInput, url string) { in.SourceURL = url },
		"external_image_url":       func(in *service.ProductInput, url string) { in.ExternalImageURL = url },
		"specs.source_url":         func(in *service.ProductInput, url string) { in.Specs = []service.SpecInput{{SourceURL: url}} },
		"specs.external_image_url": func(in *service.ProductInput, url string) { in.Specs = []service.SpecInput{{ExternalImageURL: url}} },
	}
	for field, set := range fields {
		for _, url := range []string{"http://example.com/a", "https:///a", "javascript:alert(1)", "example.com", long} {
			in := withProduct(func(in *service.ProductInput) { set(in, url) })
			_, err := e.svc.AddProduct(e.orgCtx, id, in)
			require.ErrorIs(t, err, service.ErrInvalidArgument, "%s = %.40s on add", field, url)
			_, err = e.svc.UpdateProduct(e.orgCtx, p.ID, in, nil)
			require.ErrorIs(t, err, service.ErrInvalidArgument, "%s = %.40s on update", field, url)
		}
		ok := "https://example.com/" + strings.Repeat("a", 2000-len("https://example.com/"))
		_, err := e.svc.UpdateProduct(e.orgCtx, p.ID, withProduct(func(in *service.ProductInput) { set(in, ok) }), nil)
		require.NoError(t, err, "%s of exactly 2000 characters", field)
	}
}

func TestProductRpcs_WhoMayCall(t *testing.T) {
	e := newLCEnv(t)
	id := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, id, e.manager.ID)
	p := e.addProduct(t, id, matcha())

	calls := map[string]func(ctx context.Context) error{
		"add": func(ctx context.Context) error {
			_, err := e.svc.AddProduct(ctx, id, matcha())
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := e.svc.UpdateProduct(ctx, p.ID, matcha(), nil)
			return err
		},
		"delete": func(ctx context.Context) error {
			return e.svc.DeleteProduct(ctx, p.ID)
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, call(context.Background()), service.ErrUnauthorized)
			e.setStatus(t, id, groupbuy.GroupBuyStatusDraft)
			require.ErrorIs(t, call(e.strangerCtx), service.ErrNotFound, "a draft is invisible to outsiders")
			e.setStatus(t, id, groupbuy.GroupBuyStatusActive)
			require.ErrorIs(t, call(e.strangerCtx), service.ErrPermissionDenied, "visible but not theirs")
			e.setStatus(t, id, groupbuy.GroupBuyStatusArchived)
			err := call(e.orgCtx)
			require.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
			assert.Contains(t, err.Error(), "已封存")
			e.setStatus(t, id, groupbuy.GroupBuyStatusEnded)
		})
	}
	assert.Equal(t, p, e.product(t, id, p.ID), "no rejected call changed anything")
	for _, ctx := range []context.Context{e.mgrCtx, e.adminCtx, e.orgCtx} {
		require.NoError(t, calls["update"](ctx))
	}
	require.NoError(t, calls["add"](e.mgrCtx))
	require.NoError(t, calls["delete"](e.mgrCtx))
	require.ErrorIs(t, calls["update"](e.orgCtx), service.ErrNotFound, "deleted")
}

func TestRule_AZ01_ProductIdsBelongToTheirGroupBuy(t *testing.T) {
	e := newLCEnv(t)
	a := e.create(t, nil)
	fixtures.GroupBuyManager(t, e.db, a, e.manager.ID)
	pa := e.addProduct(t, a, withProduct(func(in *service.ProductInput) { in.Specs = []service.SpecInput{{Name: "紅"}} }))
	// B belongs to the stranger; A's manager has no part in it.
	b, err := e.svc.CreateGroupBuy(e.strangerCtx, fullSettings())
	require.NoError(t, err)
	pb, err := e.svc.AddProduct(e.strangerCtx, b.GroupBuy.ID, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{Name: "藍", MaxQuantity: intp(9)}}
	}))
	require.NoError(t, err)

	_, err = e.svc.UpdateProduct(e.mgrCtx, pb.ID, withProduct(func(in *service.ProductInput) { in.Name = "搶走" }), nil)
	require.ErrorIs(t, err, service.ErrNotFound, "B's product, B a draft")
	require.ErrorIs(t, e.svc.DeleteProduct(e.mgrCtx, pb.ID), service.ErrNotFound)
	_, err = e.svc.AddProduct(e.mgrCtx, b.GroupBuy.ID, matcha())
	require.ErrorIs(t, err, service.ErrNotFound)
	// Open, B is visible to everyone; it is still not theirs to change.
	e.setStatus(t, b.GroupBuy.ID, groupbuy.GroupBuyStatusActive)
	_, err = e.svc.UpdateProduct(e.mgrCtx, pb.ID, withProduct(func(in *service.ProductInput) { in.Name = "搶走" }), nil)
	require.ErrorIs(t, err, service.ErrPermissionDenied, "B's product, B open")
	require.ErrorIs(t, e.svc.DeleteProduct(e.mgrCtx, pb.ID), service.ErrPermissionDenied)
	_, err = e.svc.AddProduct(e.mgrCtx, b.GroupBuy.ID, matcha())
	require.ErrorIs(t, err, service.ErrPermissionDenied)

	_, err = e.svc.UpdateProduct(e.mgrCtx, pa.ID, withProduct(func(in *service.ProductInput) {
		in.Specs = []service.SpecInput{{ID: pa.Specs[0].ID, Name: "紅"}, {ID: pb.Specs[0].ID, Name: "藍", MaxQuantity: intp(1)}}
	}), nil)
	require.ErrorIs(t, err, service.ErrNotFound, "B's spec in A's product")

	strangerView, err := e.svc.GetGroupBuy(e.strangerCtx, b.GroupBuy.ID)
	require.NoError(t, err)
	require.Len(t, strangerView.GroupBuy.Products, 1)
	assert.Equal(t, pb, strangerView.GroupBuy.Products[0], "B is unchanged")
	assert.Equal(t, pa, e.product(t, a, pa.ID), "A is unchanged")
}
