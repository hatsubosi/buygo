package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// GroupBuyServiceInterface defines the contract for group buy operations.
type GroupBuyServiceInterface interface {
	CreateGroupBuy(ctx context.Context, in GroupBuySettingsInput) (*GroupBuyView, error)
	RemindUnpaidGroupBuy(ctx context.Context, id string) (int, error)
	GetGroupBuy(ctx context.Context, id string) (*GroupBuyView, error)
	ListGroupBuys(ctx context.Context, limit, offset int) ([]*GroupBuyView, int, error)
	ListManagerGroupBuys(ctx context.Context, includeArchived bool, limit, offset int) ([]*ManagedGroupBuyView, int, error)
	ListPastBundles(ctx context.Context, name, excludeGroupBuyID string, limit, offset int) ([]*groupbuy.PastBundle, int, error)
	ListBundles(ctx context.Context, in ListBundlesInput) ([]*BundleView, int, error)
	CancelMyBundle(ctx context.Context, bundleID string) (*OrderView, bool, error)
	OpenBundle(ctx context.Context, in OpenBundleInput) (*BundleView, error)
	AdvanceBundles(ctx context.Context, in AdvanceBundlesInput) (*AdvanceBundlesResult, error)
	FailBundle(ctx context.Context, bundleID string, expectedConfirmedShare bool) (*BundleView, error)
	ChangeBundleOwner(ctx context.Context, in ChangeBundleOwnerInput) (*BundleView, error)
	MoveBundleItem(ctx context.Context, in MoveBundleItemInput) (*BundleView, error)
	PreviewBundleChange(ctx context.Context, in BundleChangeInput) (*BundlePreview, error)
	ListAllGroupBuys(ctx context.Context, query string, limit, offset int) ([]*GroupBuyView, int, error)
	UpdateGroupBuy(ctx context.Context, id string, in GroupBuySettingsInput) (*GroupBuyView, []*groupbuy.Product, error)
	UpdateGroupBuyStatus(ctx context.Context, id string, to groupbuy.GroupBuyStatus, newDeadline *time.Time, clearDeadline bool) (*GroupBuyView, error)
	SetDiscordWebhook(ctx context.Context, id, url string) (*GroupBuyView, error)
	SendDiscordTest(ctx context.Context, id string) (*GroupBuyView, error)
	DeleteGroupBuy(ctx context.Context, id string) error
	TransferGroupBuy(ctx context.Context, id, newCreatorID string) (*GroupBuyView, error)
	CreateManagerInvite(ctx context.Context, groupBuyID string, expiresAt *time.Time) (*groupbuy.ManagerInvite, string, error)
	RevokeManagerInvite(ctx context.Context, inviteID string) error
	RemoveManager(ctx context.Context, groupBuyID, userID string) error
	AddManagersFromFavorites(ctx context.Context, groupBuyID string, userIDs []string) ([]*user.User, error)

	SetGroupBuyVipRate(ctx context.Context, groupBuyID, rate string) (*GroupBuyView, []*groupbuy.Product, error)
	ListGroupBuyVips(ctx context.Context, groupBuyID string, limit, offset int) ([]*user.User, int, error)
	AddGroupBuyVip(ctx context.Context, groupBuyID, userID string) error
	RemoveGroupBuyVip(ctx context.Context, groupBuyID, userID string) error
	AddGroupBuyVipsFromFavorites(ctx context.Context, groupBuyID string, userIDs []string) error

	AddProduct(ctx context.Context, groupBuyID string, in ProductInput) (*groupbuy.Product, error)
	BatchAddProducts(ctx context.Context, groupBuyID string, in []ProductInput, dryRun bool) (*BatchAddResult, error)
	UpdateProduct(ctx context.Context, productID string, in ProductInput, sortOrder *int) (*groupbuy.Product, error)
	DeleteProduct(ctx context.Context, productID string) error

	SaveMyOrder(ctx context.Context, in SaveMyOrderInput) (*OrderView, bool, error)
	GetMyGroupBuyOrder(ctx context.Context, groupBuyID string) (*OrderView, error)
	GetMyOrders(ctx context.Context, limit, offset int) ([]*OrderView, int, error)
	UpdateMyPickup(ctx context.Context, in UpdateMyPickupInput) (*OrderView, error)
	CancelOrder(ctx context.Context, orderID string) error
	AddMyPayment(ctx context.Context, orderID string, in PaymentInput) (*OrderView, error)
	UpdateMyPayment(ctx context.Context, paymentID string, in PaymentInput) (*OrderView, error)
	DeleteMyPayment(ctx context.Context, paymentID string) (*OrderView, error)

	GetSpecSummary(ctx context.Context, groupBuyID string) (*groupbuy.SpecSummary, error)
	PreviewAdvance(ctx context.Context, in AdvanceInput) ([]*groupbuy.Allocation, error)
	AdvanceStatus(ctx context.Context, in AdvanceInput) ([]*groupbuy.Allocation, error)
	FailSpecItems(ctx context.Context, groupBuyID string, from groupbuy.OrderItemStatus, lines []SpecLine) ([]*groupbuy.Allocation, error)
	FailOrderItem(ctx context.Context, itemID string, quantity *int) (*OrderView, error)
	ListGroupBuyOrders(ctx context.Context, in ListOrdersInput) (*OrderList, error)
	GetOrder(ctx context.Context, orderID string) (*OrderView, error)
	GetOrderByPickupCode(ctx context.Context, code string) (groupBuyID, orderID string, err error)
	MarkOrderDelivered(ctx context.Context, orderID string, itemIDs []string) (*OrderView, error)
	AdjustOrder(ctx context.Context, in AdjustOrderInput) (*OrderView, []string, error)
	SetOrderPickup(ctx context.Context, in SetOrderPickupInput) (*OrderView, error)
	AddOrderAdjustment(ctx context.Context, orderID, label string, amount int64) (*OrderView, error)
	UpdateOrderAdjustment(ctx context.Context, adjustmentID, label string, amount int64) (*OrderView, error)
	DeleteOrderAdjustment(ctx context.Context, adjustmentID string) (*OrderView, error)
	AddTrackingNumber(ctx context.Context, target groupbuy.TrackingTarget, number, note string) ([]*groupbuy.TrackingNumber, error)
	UpdateTrackingNumber(ctx context.Context, trackingNumberID, number, note string) ([]*groupbuy.TrackingNumber, error)
	DeleteTrackingNumber(ctx context.Context, trackingNumberID string) ([]*groupbuy.TrackingNumber, error)
	AddOrderPayment(ctx context.Context, orderID string, in PaymentInput) (*OrderView, error)
	ListCosts(ctx context.Context, groupBuyID string, limit, offset int) ([]*CostView, int, error)
	AddCost(ctx context.Context, groupBuyID string, in groupbuy.CostInput) (*CostView, error)
	UpdateCost(ctx context.Context, costID string, in groupbuy.CostInput) (*CostView, error)
	DeleteCost(ctx context.Context, costID string) error
	PreviewCostShare(ctx context.Context, costID string) (*CostSharePreview, error)
	ConfirmCostShare(ctx context.Context, costID string) (*CostView, error)
	UnconfirmCostShare(ctx context.Context, costID string) (*CostView, error)
	AcceptProposal(ctx context.Context, in AcceptProposalInput) (*groupbuy.Proposal, *OrderView, error)
	RejectProposal(ctx context.Context, proposalID string, expectedVersion int, reason string) (*groupbuy.Proposal, error)
	ConvertProposedProduct(ctx context.Context, productID string) (*groupbuy.Product, error)
	ProposeProduct(ctx context.Context, in ProposeInput) (*groupbuy.Proposal, error)
	UpdateMyProposal(ctx context.Context, proposalID string, in ProposalInput) (*groupbuy.Proposal, error)
	WithdrawMyProposal(ctx context.Context, proposalID string) error
	ListMyProposals(ctx context.Context, groupBuyID string, limit, offset int) (*MyProposals, error)
	ListProposals(ctx context.Context, groupBuyID string, status groupbuy.ProposalStatus, limit, offset int) (*ProposalList, error)
	RepriceOrders(ctx context.Context, groupBuyID string, dryRun bool) (*RepriceResult, error)
	GetProfitSummary(ctx context.Context, groupBuyID string) (*ProfitView, error)
	ConfirmPayment(ctx context.Context, paymentID string, expectedAmount int64) (*OrderView, error)
	RejectPayment(ctx context.Context, paymentID, reason string) (*OrderView, error)

	ListRateRoundingTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.RateRoundingTemplate, int, error)
	CreateRateRoundingTemplate(ctx context.Context, in RateRoundingTemplateInput) (*groupbuy.RateRoundingTemplate, error)
	UpdateRateRoundingTemplate(ctx context.Context, id string, in RateRoundingTemplateInput) (*groupbuy.RateRoundingTemplate, error)
	DeleteRateRoundingTemplate(ctx context.Context, id string) error
	ListSpecTemplates(ctx context.Context, limit, offset int) ([]*groupbuy.SpecTemplate, int, error)
	CreateSpecTemplate(ctx context.Context, in SpecTemplateInput) (*groupbuy.SpecTemplate, error)
	UpdateSpecTemplate(ctx context.Context, id string, in SpecTemplateInput) (*groupbuy.SpecTemplate, error)
	DeleteSpecTemplate(ctx context.Context, id string) error
}

// EventServiceInterface defines the contract for event operations.
type EventServiceInterface interface {
	CreateEvent(ctx context.Context, in EventInput) (*EventView, error)
	RemindUnpaidEvent(ctx context.Context, id string) (int, error)
	GetEvent(ctx context.Context, id string) (*EventView, error)
	ListEvents(ctx context.Context, limit, offset int) ([]*EventView, int, error)
	ListManagerEvents(ctx context.Context, includeArchived bool, limit, offset int) ([]*ManagedEventView, int, error)
	ListAllEvents(ctx context.Context, query string, limit, offset int) ([]*EventView, int, error)
	UpdateEvent(ctx context.Context, id string, in EventInput) (*EventView, error)
	UpdateEventStatus(ctx context.Context, id string, to lifecycle.Status, newDeadline *time.Time, clearDeadline bool) (*EventView, error)
	SetDiscordWebhook(ctx context.Context, id, url string) (*EventView, error)
	SendDiscordTest(ctx context.Context, id string) (*EventView, error)
	DeleteEvent(ctx context.Context, id string) error
	TransferEvent(ctx context.Context, id, newCreatorID string) (*EventView, error)
	CreateEventManagerInvite(ctx context.Context, eventID string, expiresAt *time.Time) (*user.ManagerInvite, string, error)
	RevokeEventManagerInvite(ctx context.Context, inviteID string) error
	RemoveEventManager(ctx context.Context, eventID, userID string) error
	AddEventManagersFromFavorites(ctx context.Context, eventID string, userIDs []string) ([]*user.User, error)

	SaveMyRegistration(ctx context.Context, in SaveMyRegistrationInput) (*RegistrationView, bool, error)
	GetMyEventRegistration(ctx context.Context, eventID string) (*RegistrationView, error)
	GetMyRegistrations(ctx context.Context, limit, offset int) ([]*RegistrationView, int, error)
	CancelRegistration(ctx context.Context, registrationID string) error
	AddMyRegistrationPayment(ctx context.Context, registrationID string, in PaymentInput) (*RegistrationView, error)
	UpdateMyRegistrationPayment(ctx context.Context, paymentID string, in PaymentInput) (*RegistrationView, error)
	DeleteMyRegistrationPayment(ctx context.Context, paymentID string) (*RegistrationView, error)
	AddRegistrationPayment(ctx context.Context, registrationID string, in PaymentInput) (*RegistrationView, error)
	ConfirmRegistrationPayment(ctx context.Context, paymentID string, expectedAmount int64) (*RegistrationView, error)
	RejectRegistrationPayment(ctx context.Context, paymentID, reason string) (*RegistrationView, error)
	ListEventRegistrations(ctx context.Context, in ListRegistrationsInput) (*RegistrationList, error)
	AdjustRegistration(ctx context.Context, in AdjustRegistrationInput) (*RegistrationView, error)
	RemoveRegistration(ctx context.Context, registrationID string) error
	AddWalkInRegistration(ctx context.Context, eventID string, in WalkInInput) (*RegistrationView, error)
	UpdateWalkInRegistration(ctx context.Context, registrationID string, in WalkInInput) (*RegistrationView, error)
	SetAttendance(ctx context.Context, registrationID string, entries []AttendanceInput) (*RegistrationView, error)
	GetRegistrationByCheckinCode(ctx context.Context, code string) (*RegistrationView, error)
}

// Compile-time interface compliance checks.
var (
	_ GroupBuyServiceInterface = (*GroupBuyService)(nil)
	_ EventServiceInterface    = (*EventService)(nil)
)
