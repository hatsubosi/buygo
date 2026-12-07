package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestGroupBuyHandler_CreateGroupBuy(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	fixtures.User(t, db, "manager-1", user.RoleOrganizer)
	deadline := time.Now().Add(24 * time.Hour)

	req := &v1.CreateGroupBuyRequest{
		Title:        "Test Group Buy",
		ExchangeRate: "0.23",
		Description:  "A test group buy",
		Deadline:     timestamppb.New(deadline),
		Products: []*v1.Product{
			{
				Name:          "Product 1",
				Description:   "Desc 1",
				PriceOriginal: "100",
			},
		},
		ManagerIds: []string{fixtures.ID("manager-1")},
	}

	resp, err := h.CreateGroupBuy(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatalf("CreateGroupBuy error: %v", err)
	}

	if resp.Msg.GroupBuy.Title != req.Title {
		t.Errorf("got title %q, want %q", resp.Msg.GroupBuy.Title, req.Title)
	}
}

func TestGroupBuyHandler_GetGroupBuy(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	createResp, _ := h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{
		Title:        "Test GB",
		ExchangeRate: "0.23",
	}))

	gbID := createResp.Msg.GroupBuy.Id

	getResp, err := h.GetGroupBuy(context.Background(), connect.NewRequest(&v1.GetGroupBuyRequest{
		GroupBuyId: gbID,
	}))
	if err != nil {
		t.Fatalf("GetGroupBuy error: %v", err)
	}

	if getResp.Msg.GroupBuy.Id != gbID {
		t.Errorf("got id %q, want %q", getResp.Msg.GroupBuy.Id, gbID)
	}
}

func TestGroupBuyHandler_AddProduct(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	createResp, _ := h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{
		Title:        "Test GB",
		ExchangeRate: "0.23",
	}))

	gbID := createResp.Msg.GroupBuy.Id

	_, err := h.AddProduct(ctx, connect.NewRequest(&v1.AddProductRequest{
		GroupBuyId:    gbID,
		Name:          "New Product",
		PriceOriginal: "200",
	}))
	if err != nil {
		t.Fatalf("AddProduct error: %v", err)
	}

	getResp, _ := h.GetGroupBuy(context.Background(), connect.NewRequest(&v1.GetGroupBuyRequest{
		GroupBuyId: gbID,
	}))

	found := false
	for _, p := range getResp.Msg.Products {
		if p.Name == "New Product" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("added product not found in GroupBuy")
	}
}

func TestGroupBuyHandler_ListManagerGroupBuys(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	managerCtx := fixtures.AuthContext(fixtures.User(t, db, "manager-1", user.RoleOrganizer))
	h.CreateGroupBuy(managerCtx, connect.NewRequest(&v1.CreateGroupBuyRequest{
		Title:        "GB 1",
		ExchangeRate: "0.23",
		ManagerIds:   []string{fixtures.ID("manager-1")},
	}))

	resp, err := h.ListManagerGroupBuys(managerCtx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{
		PageSize: 10,
	}))
	if err != nil {
		t.Fatalf("ListManagerGroupBuys error: %v", err)
	}

	if len(resp.Msg.GroupBuys) != 1 {
		t.Errorf("got %d group buys, want 1", len(resp.Msg.GroupBuys))
	}
}

func TestGroupBuyHandler_CreateCategory(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))
	resp, err := h.CreateCategory(ctx, connect.NewRequest(&v1.CreateCategoryRequest{
		Name:      "Electronics",
		SpecNames: []string{"Color", "Size"},
	}))
	if err != nil {
		t.Fatalf("CreateCategory error: %v", err)
	}
	if resp.Msg.Category.Name != "Electronics" {
		t.Errorf("got name %q, want %q", resp.Msg.Category.Name, "Electronics")
	}
}

func TestGroupBuyHandler_ListCategories(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))
	if _, err := h.CreateCategory(ctx, connect.NewRequest(&v1.CreateCategoryRequest{
		Name: "Cat 1",
	})); err != nil {
		t.Fatalf("CreateCategory(Cat 1): %v", err)
	}
	if _, err := h.CreateCategory(ctx, connect.NewRequest(&v1.CreateCategoryRequest{
		Name: "Cat 2",
	})); err != nil {
		t.Fatalf("CreateCategory(Cat 2): %v", err)
	}

	resp, err := h.ListCategories(ctx, connect.NewRequest(&v1.ListCategoriesRequest{}))
	if err != nil {
		t.Fatalf("ListCategories error: %v", err)
	}
	if len(resp.Msg.Categories) != 2 {
		t.Errorf("got %d categories, want 2", len(resp.Msg.Categories))
	}
}

func TestGroupBuyHandler_PriceTemplateCRUD(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))

	// Create
	createResp, err := h.CreatePriceTemplate(ctx, connect.NewRequest(&v1.CreatePriceTemplateRequest{
		Name:           "JPY Template",
		SourceCurrency: "JPY",
		ExchangeRate:   "0.22",
		RoundingConfig: &v1.RoundingConfig{
			Method: v1.RoundingMethod_ROUNDING_METHOD_ROUND,
			Digit:  0,
		},
	}))
	if err != nil {
		t.Fatalf("CreatePriceTemplate error: %v", err)
	}
	ptID := createResp.Msg.Template.Id
	if createResp.Msg.Template.Name != "JPY Template" {
		t.Errorf("got name %q, want %q", createResp.Msg.Template.Name, "JPY Template")
	}

	// Get
	getResp, err := h.GetPriceTemplate(ctx, connect.NewRequest(&v1.GetPriceTemplateRequest{
		TemplateId: ptID,
	}))
	if err != nil {
		t.Fatalf("GetPriceTemplate error: %v", err)
	}
	if getResp.Msg.Template.Id != ptID {
		t.Errorf("got id %q, want %q", getResp.Msg.Template.Id, ptID)
	}

	// List
	listResp, err := h.ListPriceTemplates(ctx, connect.NewRequest(&v1.ListPriceTemplatesRequest{}))
	if err != nil {
		t.Fatalf("ListPriceTemplates error: %v", err)
	}
	if len(listResp.Msg.Templates) != 1 {
		t.Errorf("got %d templates, want 1", len(listResp.Msg.Templates))
	}

	// Update
	updateResp, err := h.UpdatePriceTemplate(ctx, connect.NewRequest(&v1.UpdatePriceTemplateRequest{
		TemplateId:     ptID,
		Name:           "USD Template",
		SourceCurrency: "USD",
		ExchangeRate:   "31.5",
	}))
	if err != nil {
		t.Fatalf("UpdatePriceTemplate error: %v", err)
	}
	if updateResp.Msg.Template.Name != "USD Template" {
		t.Errorf("got name %q, want %q", updateResp.Msg.Template.Name, "USD Template")
	}

	// Delete
	deleteResp, err := h.DeletePriceTemplate(ctx, connect.NewRequest(&v1.DeletePriceTemplateRequest{
		TemplateId: ptID,
	}))
	if err != nil {
		t.Fatalf("DeletePriceTemplate error: %v", err)
	}
	if deleteResp.Msg.TemplateId != ptID {
		t.Errorf("got id %q, want %q", deleteResp.Msg.TemplateId, ptID)
	}

	// Verify deleted
	listResp2, _ := h.ListPriceTemplates(ctx, connect.NewRequest(&v1.ListPriceTemplatesRequest{}))
	if len(listResp2.Msg.Templates) != 0 {
		t.Errorf("got %d templates after delete, want 0", len(listResp2.Msg.Templates))
	}
}

func TestGroupBuyHandler_ListGroupBuys(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	ctx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	resp1, _ := h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{Title: "GB 1", ExchangeRate: "0.23"}))
	resp2, _ := h.CreateGroupBuy(ctx, connect.NewRequest(&v1.CreateGroupBuyRequest{Title: "GB 2", ExchangeRate: "0.23"}))

	// Activate both so they appear in public list
	_, _ = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{
		GroupBuyId: resp1.Msg.GroupBuy.Id,
		Status:     v1.GroupBuyStatus_GROUP_BUY_STATUS_ACTIVE,
	}))
	_, _ = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{
		GroupBuyId: resp2.Msg.GroupBuy.Id,
		Status:     v1.GroupBuyStatus_GROUP_BUY_STATUS_ACTIVE,
	}))

	resp, err := h.ListGroupBuys(ctx, connect.NewRequest(&v1.ListGroupBuysRequest{
		PageSize: 10,
	}))
	if err != nil {
		t.Fatalf("ListGroupBuys error: %v", err)
	}
	if len(resp.Msg.GroupBuys) < 2 {
		t.Errorf("got %d group buys, want at least 2", len(resp.Msg.GroupBuys))
	}
}
