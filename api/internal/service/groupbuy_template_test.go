package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// validRateTemplate is a template input that passes every check.
func validRateTemplate() service.RateRoundingTemplateInput {
	return service.RateRoundingTemplateInput{
		Name: "日圓", SourceCurrency: "JPY", ExchangeRate: "0.23",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1},
	}
}

func validSpecTemplate() service.SpecTemplateInput {
	return service.SpecTemplateInput{Name: "服飾", SpecNames: []string{"S", "M", "L"}}
}

// newTemplateSvc gives a service whose clock moves on a second at every
// reading, so templates created one after another never share a
// created_at and the "oldest first" checks do not fall to the id
// tie-break.
func newTemplateSvc(t *testing.T) (*gorm.DB, *service.GroupBuyService) {
	t.Helper()
	db := pgtest.New(t)
	// Cut to the microsecond, the precision PostgreSQL stores.
	next := time.Now().Truncate(time.Microsecond)
	tick := func() time.Time { next = next.Add(time.Second); return next }
	return db, service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), tick)
}

// TestRule_PR09_ApplyingTemplateCopiesValues: a template is applied by the
// client copying its values into the group buy or product, so changing or
// deleting the template afterwards leaves what was created alone.
func TestRule_PR09_ApplyingTemplateCopiesValues(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))
	org := fixtures.AuthContext(fixtures.User(t, db, "organizer", user.RoleOrganizer))

	rate, err := svc.CreateRateRoundingTemplate(admin, validRateTemplate())
	require.NoError(t, err)
	specs, err := svc.CreateSpecTemplate(admin, validSpecTemplate())
	require.NoError(t, err)

	// The organizer reads the templates and copies the values.
	rates, _, err := svc.ListRateRoundingTemplates(org, 50, 0)
	require.NoError(t, err)
	require.Len(t, rates, 1)
	specTemplates, _, err := svc.ListSpecTemplates(org, 50, 0)
	require.NoError(t, err)
	require.Len(t, specTemplates, 1)

	created, err := svc.CreateGroupBuy(org, service.GroupBuySettingsInput{
		Title: "Snacks", SourceCurrency: rates[0].SourceCurrency, ExchangeRate: rates[0].ExchangeRate.String(),
		Rounding:    &groupbuy.RoundingConfig{Method: rates[0].Rounding.Method, Digit: rates[0].Rounding.Digit},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
	})
	require.NoError(t, err)
	var specInputs []service.SpecInput
	for _, name := range specTemplates[0].SpecNames {
		specInputs = append(specInputs, service.SpecInput{Name: name})
	}
	product, err := svc.AddProduct(org, created.GroupBuy.ID, service.ProductInput{Name: "Tee", PriceOriginal: "300", Specs: specInputs})
	require.NoError(t, err)

	// Both templates change, then go away.
	_, err = svc.UpdateRateRoundingTemplate(admin, rate.ID, service.RateRoundingTemplateInput{
		Name: "美金", SourceCurrency: "USD", ExchangeRate: "31.5",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 3},
	})
	require.NoError(t, err)
	_, err = svc.UpdateSpecTemplate(admin, specs.ID, service.SpecTemplateInput{Name: "鞋", SpecNames: []string{"39", "40"}})
	require.NoError(t, err)

	check := func(when string) {
		got, err := svc.GetGroupBuy(org, created.GroupBuy.ID)
		require.NoError(t, err, when)
		assert.Equal(t, "JPY", got.GroupBuy.SourceCurrency, when)
		assert.Equal(t, "0.23", got.GroupBuy.ExchangeRate.String(), when)
		assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}, *got.GroupBuy.Rounding, when)
		require.Len(t, got.GroupBuy.Products, 1, when)
		p := got.GroupBuy.Products[0]
		assert.Equal(t, product.PriceFinal, p.PriceFinal, when)
		var names []string
		for _, sp := range p.Specs {
			names = append(names, sp.Name)
		}
		assert.Equal(t, []string{"S", "M", "L"}, names, when)
	}
	check("after the templates were edited")

	require.NoError(t, svc.DeleteRateRoundingTemplate(admin, rate.ID))
	require.NoError(t, svc.DeleteSpecTemplate(admin, specs.ID))
	check("after the templates were deleted")
}

// TestRule_PR10_TemplatesWritableBySysadminOnly: only a sysadmin creates,
// edits or deletes templates; organizers, sysadmins and anyone who runs a
// group buy or event may read them. Not signed in is Unauthorized, everyone
// else is PermissionDenied.
func TestRule_PR10_TemplatesWritableBySysadminOnly(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))
	org := fixtures.AuthContext(fixtures.User(t, db, "organizer", user.RoleOrganizer))
	plain := fixtures.AuthContext(fixtures.User(t, db, "plain", user.RoleUser))
	managerUser := fixtures.User(t, db, "manager", user.RoleUser)
	manager := fixtures.AuthContext(managerUser)

	// The manager runs a group buy of the organizer; plain runs nothing.
	gb, err := svc.CreateGroupBuy(org, snackSettings("0.23", groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}))
	require.NoError(t, err)
	fixtures.GroupBuyManager(t, db, gb.GroupBuy.ID, managerUser.ID)

	rate, err := svc.CreateRateRoundingTemplate(admin, validRateTemplate())
	require.NoError(t, err)
	spec, err := svc.CreateSpecTemplate(admin, validSpecTemplate())
	require.NoError(t, err)

	reads := map[string]func(context.Context) error{
		"ListRateRoundingTemplates": func(c context.Context) error { _, _, err := svc.ListRateRoundingTemplates(c, 50, 0); return err },
		"ListSpecTemplates":         func(c context.Context) error { _, _, err := svc.ListSpecTemplates(c, 50, 0); return err },
	}
	writes := map[string]func(context.Context) error{
		"CreateRateRoundingTemplate": func(c context.Context) error {
			_, err := svc.CreateRateRoundingTemplate(c, validRateTemplate())
			return err
		},
		"UpdateRateRoundingTemplate": func(c context.Context) error {
			_, err := svc.UpdateRateRoundingTemplate(c, rate.ID, validRateTemplate())
			return err
		},
		"DeleteRateRoundingTemplate": func(c context.Context) error { return svc.DeleteRateRoundingTemplate(c, rate.ID) },
		"CreateSpecTemplate": func(c context.Context) error {
			_, err := svc.CreateSpecTemplate(c, validSpecTemplate())
			return err
		},
		"UpdateSpecTemplate": func(c context.Context) error {
			_, err := svc.UpdateSpecTemplate(c, spec.ID, validSpecTemplate())
			return err
		},
		"DeleteSpecTemplate": func(c context.Context) error { return svc.DeleteSpecTemplate(c, spec.ID) },
	}

	for name, call := range reads {
		assert.ErrorIs(t, call(context.Background()), service.ErrUnauthorized, name+" anonymous")
		assert.ErrorIs(t, call(plain), service.ErrPermissionDenied, name+" a user who runs nothing")
		assert.NoError(t, call(manager), name+" a manager")
		assert.NoError(t, call(org), name+" an organizer")
		assert.NoError(t, call(admin), name+" a sysadmin")
	}
	for name, call := range writes {
		assert.ErrorIs(t, call(context.Background()), service.ErrUnauthorized, name+" anonymous")
		for who, c := range map[string]context.Context{"plain": plain, "manager": manager, "organizer": org} {
			assert.ErrorIs(t, call(c), service.ErrPermissionDenied, name+" "+who)
		}
	}

	// Nothing the refused calls tried reached the tables.
	rates, _, err := svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	require.Len(t, rates, 1)
	assert.Equal(t, "日圓", rates[0].Name)
	specs, _, err := svc.ListSpecTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Len(t, specs, 1)

	// The sysadmin may write. A fixed order: each delete comes after the
	// update of the same row, which map order would not promise.
	for _, name := range []string{
		"CreateRateRoundingTemplate", "UpdateRateRoundingTemplate", "DeleteRateRoundingTemplate",
		"CreateSpecTemplate", "UpdateSpecTemplate", "DeleteSpecTemplate",
	} {
		require.NoError(t, writes[name](admin), name)
	}
	require.Len(t, writes, 6, "every write above is in the ordered list")
}

func TestRateRoundingTemplate_CRUD(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))

	empty, _, err := svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Empty(t, empty)

	first, err := svc.CreateRateRoundingTemplate(admin, validRateTemplate())
	require.NoError(t, err)
	assert.NotEmpty(t, first.ID)
	assert.Equal(t, "0.23", first.ExchangeRate.String())
	assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1}, first.Rounding)
	second, err := svc.CreateRateRoundingTemplate(admin, service.RateRoundingTemplateInput{
		Name: "歐元", SourceCurrency: "EUR", ExchangeRate: "34.123456",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
	})
	require.NoError(t, err)

	list, _, err := svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{first.ID, second.ID}, []string{list[0].ID, list[1].ID}, "oldest first")
	assert.Equal(t, "34.123456", list[1].ExchangeRate.String())

	updated, err := svc.UpdateRateRoundingTemplate(admin, first.ID, service.RateRoundingTemplateInput{
		Name: "新日圓", SourceCurrency: "TWD", ExchangeRate: "1",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 4},
	})
	require.NoError(t, err)
	assert.Equal(t, first.ID, updated.ID)
	assert.Equal(t, "新日圓", updated.Name)
	list, _, err = svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Equal(t, "TWD", list[0].SourceCurrency)
	assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 4}, list[0].Rounding)
	assert.True(t, list[0].CreatedAt.Equal(first.CreatedAt), "an update keeps the creation time")
	assert.Equal(t, "歐元", list[1].Name, "the other template is untouched")

	missing := uuid.NewString()
	_, err = svc.UpdateRateRoundingTemplate(admin, missing, validRateTemplate())
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, svc.DeleteRateRoundingTemplate(admin, missing), service.ErrNotFound)

	require.NoError(t, svc.DeleteRateRoundingTemplate(admin, first.ID))
	list, _, err = svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, second.ID, list[0].ID)
}

func TestSpecTemplate_CRUD(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))

	first, err := svc.CreateSpecTemplate(admin, validSpecTemplate())
	require.NoError(t, err)
	assert.NotEmpty(t, first.ID)
	second, err := svc.CreateSpecTemplate(admin, service.SpecTemplateInput{Name: "鞋", SpecNames: []string{"39", "40"}})
	require.NoError(t, err)

	list, _, err := svc.ListSpecTemplates(admin, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{first.ID, second.ID}, []string{list[0].ID, list[1].ID}, "oldest first")
	assert.Equal(t, []string{"S", "M", "L"}, list[0].SpecNames, "the order of the names is kept")

	updated, err := svc.UpdateSpecTemplate(admin, first.ID, service.SpecTemplateInput{Name: "褲", SpecNames: []string{"XL", "XS"}})
	require.NoError(t, err)
	assert.Equal(t, "褲", updated.Name)
	list, _, err = svc.ListSpecTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"XL", "XS"}, list[0].SpecNames)
	assert.True(t, list[0].CreatedAt.Equal(first.CreatedAt))

	missing := uuid.NewString()
	_, err = svc.UpdateSpecTemplate(admin, missing, validSpecTemplate())
	assert.ErrorIs(t, err, service.ErrNotFound)
	assert.ErrorIs(t, svc.DeleteSpecTemplate(admin, missing), service.ErrNotFound)

	require.NoError(t, svc.DeleteSpecTemplate(admin, second.ID))
	list, _, err = svc.ListSpecTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Len(t, list, 1)
}

func TestRateRoundingTemplate_Validation(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))
	existing, err := svc.CreateRateRoundingTemplate(admin, validRateTemplate())
	require.NoError(t, err)

	bad := map[string]func(*service.RateRoundingTemplateInput){
		"empty name":             func(in *service.RateRoundingTemplateInput) { in.Name = "" },
		"blank name":             func(in *service.RateRoundingTemplateInput) { in.Name = "  " },
		"name of 51 characters":  func(in *service.RateRoundingTemplateInput) { in.Name = strings.Repeat("字", 51) },
		"empty currency":         func(in *service.RateRoundingTemplateInput) { in.SourceCurrency = "" },
		"lower-case currency":    func(in *service.RateRoundingTemplateInput) { in.SourceCurrency = "jpy" },
		"two-letter currency":    func(in *service.RateRoundingTemplateInput) { in.SourceCurrency = "JP" },
		"four-letter currency":   func(in *service.RateRoundingTemplateInput) { in.SourceCurrency = "JPYX" },
		"empty rate":             func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "" },
		"zero rate":              func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0" },
		"all-zero decimal rate":  func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0.000000" },
		"negative rate":          func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "-1" },
		"rate with 7 decimals":   func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0.1234567" },
		"rate with 7 int digits": func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "1234567" },
		"rate in exponent form":  func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "1e2" },
		"rate with a space":      func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = " 0.23" },
		"rate with a comma":      func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0,23" },
		"rate with no digits":    func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0." },
		"no rounding":            func(in *service.RateRoundingTemplateInput) { in.Rounding = nil },
		"unspecified method":     func(in *service.RateRoundingTemplateInput) { in.Rounding = &groupbuy.RoundingConfig{Digit: 1} },
		"unknown method":         func(in *service.RateRoundingTemplateInput) { in.Rounding = &groupbuy.RoundingConfig{Method: 9} },
		"negative digit": func(in *service.RateRoundingTemplateInput) {
			in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: -1}
		},
		"digit 5": func(in *service.RateRoundingTemplateInput) {
			in.Rounding = &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 5}
		},
	}
	for name, mutate := range bad {
		in := validRateTemplate()
		mutate(&in)
		_, err := svc.CreateRateRoundingTemplate(admin, in)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "create: "+name)
		_, err = svc.UpdateRateRoundingTemplate(admin, existing.ID, in)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "update: "+name)
	}

	// The edges that are fine: 50 characters, rate 999999.999999, TWD, digit 0 and 4.
	for _, mutate := range []func(*service.RateRoundingTemplateInput){
		func(in *service.RateRoundingTemplateInput) { in.Name = strings.Repeat("字", 50) },
		func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "999999.999999" },
		func(in *service.RateRoundingTemplateInput) { in.ExchangeRate = "0.000001" },
		func(in *service.RateRoundingTemplateInput) { in.SourceCurrency = "TWD" },
		func(in *service.RateRoundingTemplateInput) { in.Rounding.Digit = 0 },
		func(in *service.RateRoundingTemplateInput) { in.Rounding.Digit = 4 },
	} {
		in := validRateTemplate()
		mutate(&in)
		_, err := svc.CreateRateRoundingTemplate(admin, in)
		assert.NoError(t, err)
	}

	list, _, err := svc.ListRateRoundingTemplates(admin, 50, 0)
	require.NoError(t, err)
	assert.Equal(t, "日圓", list[0].Name, "no refused update changed the existing template")
	assert.Equal(t, "0.23", list[0].ExchangeRate.String())
	assert.Len(t, list, 7, "no refused create wrote a row")
}

func TestSpecTemplate_Validation(t *testing.T) {
	db, svc := newTemplateSvc(t)
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))
	existing, err := svc.CreateSpecTemplate(admin, validSpecTemplate())
	require.NoError(t, err)

	bad := map[string]func(*service.SpecTemplateInput){
		"empty name":              func(in *service.SpecTemplateInput) { in.Name = "" },
		"blank name":              func(in *service.SpecTemplateInput) { in.Name = " " },
		"name of 51 characters":   func(in *service.SpecTemplateInput) { in.Name = strings.Repeat("字", 51) },
		"no spec names":           func(in *service.SpecTemplateInput) { in.SpecNames = nil },
		"an empty spec name":      func(in *service.SpecTemplateInput) { in.SpecNames = []string{"S", ""} },
		"a blank spec name":       func(in *service.SpecTemplateInput) { in.SpecNames = []string{"S", "  "} },
		"a spec name of 51 chars": func(in *service.SpecTemplateInput) { in.SpecNames = []string{strings.Repeat("字", 51)} },
		"a repeated spec name":    func(in *service.SpecTemplateInput) { in.SpecNames = []string{"S", "M", "S"} },
		"a repeat after trimming": func(in *service.SpecTemplateInput) { in.SpecNames = []string{"S", " S "} },
	}
	for name, mutate := range bad {
		in := validSpecTemplate()
		mutate(&in)
		_, err := svc.CreateSpecTemplate(admin, in)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "create: "+name)
		_, err = svc.UpdateSpecTemplate(admin, existing.ID, in)
		assert.ErrorIs(t, err, service.ErrInvalidArgument, "update: "+name)
	}

	in := validSpecTemplate()
	in.Name = strings.Repeat("字", 50)
	in.SpecNames = []string{strings.Repeat("字", 50)}
	_, err = svc.CreateSpecTemplate(admin, in)
	assert.NoError(t, err, "50 characters is the limit, not 50 bytes")

	// Spec names are stored trimmed, as a product's spec names are, so a
	// template always fits a product.
	in = validSpecTemplate()
	in.SpecNames = []string{" S ", "M\t"}
	trimmed, err := svc.CreateSpecTemplate(admin, in)
	require.NoError(t, err)
	assert.Equal(t, []string{"S", "M"}, trimmed.SpecNames)

	list, _, err := svc.ListSpecTemplates(admin, 50, 0)
	require.NoError(t, err)
	require.Len(t, list, 3, "no refused call wrote a row")
	assert.Equal(t, []string{"S", "M", "L"}, list[0].SpecNames)
}
