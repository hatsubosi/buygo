package service

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// GroupBuyServiceInterface defines the contract for group buy operations.
type GroupBuyServiceInterface interface {
	CreateGroupBuy(ctx context.Context, in GroupBuySettingsInput) (*GroupBuyView, error)
	GetGroupBuy(ctx context.Context, id string) (*GroupBuyView, error)
	ListGroupBuys(ctx context.Context, limit, offset int) ([]*GroupBuyView, int, error)
	ListManagerGroupBuys(ctx context.Context, includeArchived bool, limit, offset int) ([]*ManagedGroupBuyView, int, error)
	ListAllGroupBuys(ctx context.Context, query string, limit, offset int) ([]*GroupBuyView, int, error)
	UpdateGroupBuy(ctx context.Context, id string, in GroupBuySettingsInput) (*GroupBuyView, []*groupbuy.Product, error)
	UpdateGroupBuyStatus(ctx context.Context, id string, to groupbuy.GroupBuyStatus, newDeadline *time.Time, clearDeadline bool) (*GroupBuyView, error)
	DeleteGroupBuy(ctx context.Context, id string) error
	TransferGroupBuy(ctx context.Context, id, newCreatorID string) (*GroupBuyView, error)
	CreateManagerInvite(ctx context.Context, groupBuyID string, expiresAt *time.Time) (*groupbuy.ManagerInvite, string, error)
	RevokeManagerInvite(ctx context.Context, inviteID string) error
	RemoveManager(ctx context.Context, groupBuyID, userID string) error
	AddManagersFromFavorites(ctx context.Context, groupBuyID string, userIDs []string) ([]*user.User, error)

	AddProduct(ctx context.Context, groupBuyID string, in ProductInput) (*groupbuy.Product, error)
	BatchAddProducts(ctx context.Context, groupBuyID string, in []ProductInput, dryRun bool) (*BatchAddResult, error)
	UpdateProduct(ctx context.Context, productID string, in ProductInput, sortOrder *int) (*groupbuy.Product, error)
	DeleteProduct(ctx context.Context, productID string) error

	CreateCategory(ctx context.Context, name string, specNames []string) (*groupbuy.Category, error)
	ListCategories(ctx context.Context) ([]*groupbuy.Category, error)

	CreatePriceTemplate(ctx context.Context, name, sourceCurrency string, rate decimal.Decimal, rounding *groupbuy.RoundingConfig) (*groupbuy.PriceTemplate, error)
	ListPriceTemplates(ctx context.Context) ([]*groupbuy.PriceTemplate, error)
	GetPriceTemplate(ctx context.Context, id string) (*groupbuy.PriceTemplate, error)
	UpdatePriceTemplate(ctx context.Context, id, name, sourceCurrency string, rate decimal.Decimal, rounding *groupbuy.RoundingConfig) (*groupbuy.PriceTemplate, error)
	DeletePriceTemplate(ctx context.Context, id string) error
}

// EventServiceInterface defines the contract for event operations.
type EventServiceInterface interface {
	CreateEvent(ctx context.Context, title, description, location, coverImage string, start, end time.Time, registrationDeadline *time.Time, paymentMethods []string, allowModification bool, managerIDs []string, items []*event.EventItem, discounts []*event.DiscountRule) (*event.Event, error)
	ListEvents(ctx context.Context, limit, offset int) ([]*event.Event, error)
	ListManagerEvents(ctx context.Context, limit, offset int) ([]*event.Event, error)
	GetEvent(ctx context.Context, id string) (*event.Event, error)
	UpdateEvent(ctx context.Context, id string, title, desc, location, cover string, start, end time.Time, allowMod bool, items []*event.EventItem, managerIDs []string, discounts []*event.DiscountRule) (*event.Event, error)
	UpdateEventStatus(ctx context.Context, id string, status event.EventStatus) (*event.Event, error)

	RegisterEvent(ctx context.Context, eventID string, items []*event.RegistrationItem, contactInfo, notes string) (*event.Registration, error)
	UpdateRegistration(ctx context.Context, regID string, items []*event.RegistrationItem, contactInfo, notes string) (*event.Registration, error)
	UpdateRegistrationStatus(ctx context.Context, regID string, status event.RegistrationStatus, paymentStatus event.PaymentStatus) (*event.Registration, error)
	CancelRegistration(ctx context.Context, regID string) error
	GetMyRegistrations(ctx context.Context) ([]*event.Registration, error)
	ListEventRegistrations(ctx context.Context, eventID string) ([]*event.Registration, error)
}

// Compile-time interface compliance checks.
var (
	_ GroupBuyServiceInterface = (*GroupBuyService)(nil)
	_ EventServiceInterface    = (*EventService)(nil)
)
