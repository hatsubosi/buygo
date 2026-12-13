package service

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Templates are site-wide. Applying one is a copy the client makes (PR-09),
// so nothing here knows which group buy or product used a template.

// maxTemplateNameRunes is the tables' CHECK on name, in characters.
const maxTemplateNameRunes = 50

// RateRoundingTemplateInput is a rate and rounding template as the create and
// update calls receive it. The rate is a decimal string (A-2).
type RateRoundingTemplateInput struct {
	Name           string
	SourceCurrency string
	ExchangeRate   string
	Rounding       *groupbuy.RoundingConfig
}

// SpecTemplateInput is a spec name template as the create and update calls
// receive it.
type SpecTemplateInput struct {
	Name      string
	SpecNames []string
}

// requireTemplateReader lets organizers, sysadmins and anyone who creates or
// manages a group buy or an event through (PR-10).
func (s *GroupBuyService) requireTemplateReader(ctx context.Context) error {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	manages, err := canManageAnything(ctx, s.repo, id.UserID, id.Role)
	if err != nil {
		return err
	}
	if !manages {
		return ErrPermissionDenied
	}
	return nil
}

// requireTemplateWriter lets only a sysadmin through (PR-10).
func requireTemplateWriter(ctx context.Context) error {
	_, _, err := requireRole(ctx, user.RoleSysAdmin)
	return err
}

func checkTemplateName(name string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > maxTemplateNameRunes {
		return invalid("name 必填，最多 %d 字", maxTemplateNameRunes)
	}
	return nil
}

// parseRateRoundingTemplate checks the input and returns the template
// without an ID or creation time.
func parseRateRoundingTemplate(in RateRoundingTemplateInput) (*groupbuy.RateRoundingTemplate, error) {
	if err := checkTemplateName(in.Name); err != nil {
		return nil, err
	}
	if err := money.CheckCurrency("source_currency", in.SourceCurrency); err != nil {
		return nil, err
	}
	rate, err := money.ParseRate("exchange_rate", in.ExchangeRate)
	if err != nil {
		return nil, err
	}
	if in.Rounding == nil || in.Rounding.Method == groupbuy.RoundingMethodUnspecified {
		return nil, invalid("rounding.method 必填")
	}
	if in.Rounding.Method < groupbuy.RoundingMethodFloor || in.Rounding.Method > groupbuy.RoundingMethodRound {
		return nil, invalid("rounding.method 不合法")
	}
	if in.Rounding.Digit < 0 || in.Rounding.Digit > maxRoundingDigit {
		return nil, invalid("rounding.digit 必須是 0 到 %d", maxRoundingDigit)
	}
	return &groupbuy.RateRoundingTemplate{
		Name: in.Name, SourceCurrency: in.SourceCurrency, ExchangeRate: rate, Rounding: *in.Rounding,
	}, nil
}

// parseSpecTemplate checks the input: at least one spec name, each one
// filled in, at most as long as a product's spec name and not repeated (a
// product refuses repeated names, so the template would be unusable).
func parseSpecTemplate(in SpecTemplateInput) (*groupbuy.SpecTemplate, error) {
	if err := checkTemplateName(in.Name); err != nil {
		return nil, err
	}
	if len(in.SpecNames) == 0 {
		return nil, invalid("spec_names 至少要有一個")
	}
	// Names are trimmed and compared the way a product's spec names are (A-1e).
	seen := map[string]bool{}
	names := make([]string, 0, len(in.SpecNames))
	for _, raw := range in.SpecNames {
		n := strings.TrimSpace(raw)
		switch {
		case n == "" || utf8.RuneCountInString(n) > maxSpecNameRunes:
			return nil, invalid("規格名稱必填，最多 %d 字", maxSpecNameRunes)
		case seen[n]:
			return nil, invalid("規格名稱「%s」重複", n)
		}
		seen[n] = true
		names = append(names, n)
	}
	return &groupbuy.SpecTemplate{Name: in.Name, SpecNames: names}, nil
}

// ListRateRoundingTemplates returns one page of the rate and rounding templates, oldest first (PG-01).
func (s *GroupBuyService) ListRateRoundingTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.RateRoundingTemplate, int, error) {
	if err := s.requireTemplateReader(ctx); err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	return s.repo.ListRateRoundingTemplates(ctx, limit, offset)
}

// CreateRateRoundingTemplate creates a template (sysadmin only).
func (s *GroupBuyService) CreateRateRoundingTemplate(ctx context.Context, in RateRoundingTemplateInput) (*groupbuy.RateRoundingTemplate, error) {
	if err := requireTemplateWriter(ctx); err != nil {
		return nil, err
	}
	t, err := parseRateRoundingTemplate(in)
	if err != nil {
		return nil, err
	}
	t.ID, t.CreatedAt = uuid.NewString(), s.now()
	if err := s.repo.CreateRateRoundingTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateRateRoundingTemplate replaces a template's values (sysadmin only).
// Group buys that copied it keep what they copied.
func (s *GroupBuyService) UpdateRateRoundingTemplate(ctx context.Context, id string, in RateRoundingTemplateInput) (*groupbuy.RateRoundingTemplate, error) {
	if err := requireTemplateWriter(ctx); err != nil {
		return nil, err
	}
	t, err := parseRateRoundingTemplate(in)
	if err != nil {
		return nil, err
	}
	t.ID = id
	if err := s.repo.UpdateRateRoundingTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// DeleteRateRoundingTemplate deletes a template (sysadmin only).
func (s *GroupBuyService) DeleteRateRoundingTemplate(ctx context.Context, id string) error {
	if err := requireTemplateWriter(ctx); err != nil {
		return err
	}
	return s.repo.DeleteRateRoundingTemplate(ctx, id)
}

// ListSpecTemplates returns one page of the spec templates, oldest first (PG-01).
func (s *GroupBuyService) ListSpecTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.SpecTemplate, int, error) {
	if err := s.requireTemplateReader(ctx); err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	return s.repo.ListSpecTemplates(ctx, limit, offset)
}

// CreateSpecTemplate creates a template (sysadmin only).
func (s *GroupBuyService) CreateSpecTemplate(ctx context.Context, in SpecTemplateInput) (*groupbuy.SpecTemplate, error) {
	if err := requireTemplateWriter(ctx); err != nil {
		return nil, err
	}
	t, err := parseSpecTemplate(in)
	if err != nil {
		return nil, err
	}
	t.ID, t.CreatedAt = uuid.NewString(), s.now()
	if err := s.repo.CreateSpecTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateSpecTemplate replaces a template's values (sysadmin only). Products
// that copied it keep what they copied.
func (s *GroupBuyService) UpdateSpecTemplate(ctx context.Context, id string, in SpecTemplateInput) (*groupbuy.SpecTemplate, error) {
	if err := requireTemplateWriter(ctx); err != nil {
		return nil, err
	}
	t, err := parseSpecTemplate(in)
	if err != nil {
		return nil, err
	}
	t.ID = id
	if err := s.repo.UpdateSpecTemplate(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// DeleteSpecTemplate deletes a template (sysadmin only).
func (s *GroupBuyService) DeleteSpecTemplate(ctx context.Context, id string) error {
	if err := requireTemplateWriter(ctx); err != nil {
		return err
	}
	return s.repo.DeleteSpecTemplate(ctx, id)
}
