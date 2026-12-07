package handler

import (
	"context"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type GroupBuyHandler struct {
	svc service.GroupBuyServiceInterface
}

func NewGroupBuyHandler(svc service.GroupBuyServiceInterface) *GroupBuyHandler {
	return &GroupBuyHandler{svc: svc}
}

// Ensure implementation
var _ buygov1connect.GroupBuyServiceHandler = (*GroupBuyHandler)(nil)

func (h *GroupBuyHandler) CreateGroupBuy(ctx context.Context, req *connect.Request[v1.CreateGroupBuyRequest]) (*connect.Response[v1.CreateGroupBuyResponse], error) {
	v, err := h.svc.CreateGroupBuy(ctx, fromProtoSettings(req.Msg.Settings))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateGroupBuyResponse{GroupBuy: toProtoGroupBuy(v)}), nil
}

func (h *GroupBuyHandler) GetGroupBuy(ctx context.Context, req *connect.Request[v1.GetGroupBuyRequest]) (*connect.Response[v1.GetGroupBuyResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.GetGroupBuy(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetGroupBuyResponse{
		GroupBuy: toProtoGroupBuy(v),
		Products: toProtoProducts(v.GroupBuy.Products),
	}), nil
}

func (h *GroupBuyHandler) ListGroupBuys(ctx context.Context, req *connect.Request[v1.ListGroupBuysRequest]) (*connect.Response[v1.ListGroupBuysResponse], error) {
	limit, offset := pageOf(req.Msg.Page)
	views, total, err := h.svc.ListGroupBuys(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.GroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoGroupBuy(v))
	}
	return connect.NewResponse(&v1.ListGroupBuysResponse{GroupBuys: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) ListManagerGroupBuys(ctx context.Context, req *connect.Request[v1.ListManagerGroupBuysRequest]) (*connect.Response[v1.ListManagerGroupBuysResponse], error) {
	limit, offset := pageOf(req.Msg.Page)
	views, total, err := h.svc.ListManagerGroupBuys(ctx, req.Msg.IncludeArchived, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.ManagerGroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, &v1.ManagerGroupBuy{
			GroupBuy:     toProtoGroupBuy(&v.GroupBuyView),
			OrderCount:   safeIntToInt32(v.OrderCount),
			ItemQuantity: safeIntToInt32(v.ItemQuantity),
			// PendingPaymentCount and DeliverableOrderCount stay 0 until 3-6 and 4-4.
		})
	}
	return connect.NewResponse(&v1.ListManagerGroupBuysResponse{GroupBuys: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) ListAllGroupBuys(ctx context.Context, req *connect.Request[v1.ListAllGroupBuysRequest]) (*connect.Response[v1.ListAllGroupBuysResponse], error) {
	limit, offset := pageOf(req.Msg.Page)
	views, total, err := h.svc.ListAllGroupBuys(ctx, req.Msg.Query, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.GroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoGroupBuy(v))
	}
	return connect.NewResponse(&v1.ListAllGroupBuysResponse{GroupBuys: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) UpdateGroupBuy(ctx context.Context, req *connect.Request[v1.UpdateGroupBuyRequest]) (*connect.Response[v1.UpdateGroupBuyResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, repriced, err := h.svc.UpdateGroupBuy(ctx, req.Msg.Id, fromProtoSettings(req.Msg.Settings))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateGroupBuyResponse{
		GroupBuy:         toProtoGroupBuy(v),
		RepricedProducts: toProtoProducts(repriced),
	}), nil
}

func (h *GroupBuyHandler) UpdateGroupBuyStatus(ctx context.Context, req *connect.Request[v1.UpdateGroupBuyStatusRequest]) (*connect.Response[v1.UpdateGroupBuyStatusResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateGroupBuyStatus(ctx, req.Msg.Id, fromProtoLifecycleStatus(req.Msg.Status), toTime(req.Msg.NewDeadline), req.Msg.ClearDeadline)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateGroupBuyStatusResponse{GroupBuy: toProtoGroupBuy(v)}), nil
}

func (h *GroupBuyHandler) DeleteGroupBuy(ctx context.Context, req *connect.Request[v1.DeleteGroupBuyRequest]) (*connect.Response[v1.DeleteGroupBuyResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteGroupBuy(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteGroupBuyResponse{}), nil
}

func (h *GroupBuyHandler) TransferGroupBuy(ctx context.Context, req *connect.Request[v1.TransferGroupBuyRequest]) (*connect.Response[v1.TransferGroupBuyResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := checkID(req.Msg.NewCreatorUserId); err != nil {
		return nil, err
	}
	v, err := h.svc.TransferGroupBuy(ctx, req.Msg.Id, req.Msg.NewCreatorUserId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.TransferGroupBuyResponse{GroupBuy: toProtoGroupBuy(v)}), nil
}

func (h *GroupBuyHandler) CreateManagerInvite(ctx context.Context, req *connect.Request[v1.CreateManagerInviteRequest]) (*connect.Response[v1.CreateManagerInviteResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	var expiresAt *time.Time
	if req.Msg.ExpiresAt != nil {
		t := req.Msg.ExpiresAt.AsTime()
		expiresAt = &t
	}
	inv, token, err := h.svc.CreateManagerInvite(ctx, req.Msg.GroupBuyId, expiresAt)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateManagerInviteResponse{Invite: toProtoManagerInvite(inv), Token: token}), nil
}

func (h *GroupBuyHandler) RevokeManagerInvite(ctx context.Context, req *connect.Request[v1.RevokeManagerInviteRequest]) (*connect.Response[v1.RevokeManagerInviteResponse], error) {
	if err := checkID(req.Msg.InviteId); err != nil {
		return nil, err
	}
	if err := h.svc.RevokeManagerInvite(ctx, req.Msg.InviteId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RevokeManagerInviteResponse{}), nil
}

func (h *GroupBuyHandler) RemoveManager(ctx context.Context, req *connect.Request[v1.RemoveManagerRequest]) (*connect.Response[v1.RemoveManagerResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveManager(ctx, req.Msg.GroupBuyId, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveManagerResponse{}), nil
}

func (h *GroupBuyHandler) AddManagersFromFavorites(ctx context.Context, req *connect.Request[v1.AddManagersFromFavoritesRequest]) (*connect.Response[v1.AddManagersFromFavoritesResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	// A malformed ID is not on anyone's list: NotFound, like an unknown one.
	if err := checkIDs(req.Msg.UserIds); err != nil {
		return nil, err
	}
	managers, err := h.svc.AddManagersFromFavorites(ctx, req.Msg.GroupBuyId, req.Msg.UserIds)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.AddManagersFromFavoritesResponse{}
	for _, m := range managers {
		out.Managers = append(out.Managers, toProtoUserRef(m))
	}
	return connect.NewResponse(out), nil
}

func (h *GroupBuyHandler) AddProduct(ctx context.Context, req *connect.Request[v1.AddProductRequest]) (*connect.Response[v1.AddProductResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	in, err := fromProtoProductInput(req.Msg.Product)
	if err != nil {
		return nil, err
	}
	p, err := h.svc.AddProduct(ctx, req.Msg.GroupBuyId, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddProductResponse{Product: toProtoProduct(p)}), nil
}

func (h *GroupBuyHandler) BatchAddProducts(ctx context.Context, req *connect.Request[v1.BatchAddProductsRequest]) (*connect.Response[v1.BatchAddProductsResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	items := make([]service.ProductInput, len(req.Msg.Products))
	for i, p := range req.Msg.Products {
		items[i] = fromProtoProductItem(p)
	}
	res, err := h.svc.BatchAddProducts(ctx, req.Msg.GroupBuyId, items, req.Msg.DryRun)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.BatchAddProductsResponse{Written: res.Written}
	for _, p := range res.Products {
		out.Products = append(out.Products, toProtoProduct(p))
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, &v1.BatchItemError{
			ProductIndex: int32(e.ProductIndex), SpecIndex: int32(e.SpecIndex), Field: e.Field, Message: e.Message,
		})
	}
	return connect.NewResponse(out), nil
}

func (h *GroupBuyHandler) UpdateProduct(ctx context.Context, req *connect.Request[v1.UpdateProductRequest]) (*connect.Response[v1.UpdateProductResponse], error) {
	if err := checkID(req.Msg.ProductId); err != nil {
		return nil, err
	}
	in, err := fromProtoProductInput(req.Msg.Product)
	if err != nil {
		return nil, err
	}
	var sortOrder *int
	if req.Msg.SortOrder != nil {
		n := int(*req.Msg.SortOrder)
		sortOrder = &n
	}
	p, err := h.svc.UpdateProduct(ctx, req.Msg.ProductId, in, sortOrder)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateProductResponse{Product: toProtoProduct(p)}), nil
}

func (h *GroupBuyHandler) DeleteProduct(ctx context.Context, req *connect.Request[v1.DeleteProductRequest]) (*connect.Response[v1.DeleteProductResponse], error) {
	if err := checkID(req.Msg.ProductId); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteProduct(ctx, req.Msg.ProductId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteProductResponse{}), nil
}

func (h *GroupBuyHandler) CreateCategory(ctx context.Context, req *connect.Request[v1.CreateCategoryRequest]) (*connect.Response[v1.CreateCategoryResponse], error) {
	if err := validateRequired(req.Msg.Name, "name"); err != nil {
		return nil, err
	}
	if err := validateMaxLength(req.Msg.Name, "name", 100); err != nil {
		return nil, err
	}
	c, err := h.svc.CreateCategory(ctx, req.Msg.Name, req.Msg.SpecNames)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.CreateCategoryResponse{
		Category: toProtoCategory(c),
	}), nil
}

func (h *GroupBuyHandler) ListCategories(ctx context.Context, req *connect.Request[v1.ListCategoriesRequest]) (*connect.Response[v1.ListCategoriesResponse], error) {
	categories, err := h.svc.ListCategories(ctx)
	if err != nil {
		return nil, mapError(err)
	}

	var protoCategories []*v1.Category
	for _, c := range categories {
		protoCategories = append(protoCategories, toProtoCategory(c))
	}

	return connect.NewResponse(&v1.ListCategoriesResponse{
		Categories: protoCategories,
	}), nil
}

// PriceTemplate Handlers

func (h *GroupBuyHandler) CreatePriceTemplate(ctx context.Context, req *connect.Request[v1.CreatePriceTemplateRequest]) (*connect.Response[v1.CreatePriceTemplateResponse], error) {
	if err := validateRequired(req.Msg.Name, "name"); err != nil {
		return nil, err
	}
	if err := validateMaxLength(req.Msg.Name, "name", 100); err != nil {
		return nil, err
	}
	rate, err := money.ParseRate("exchange_rate", req.Msg.ExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}
	rounding := fromProtoRoundingConfig(req.Msg.RoundingConfig)

	pt, err := h.svc.CreatePriceTemplate(ctx, req.Msg.Name, req.Msg.SourceCurrency, rate, rounding)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.CreatePriceTemplateResponse{
		Template: toProtoPriceTemplate(pt),
	}), nil
}

func (h *GroupBuyHandler) ListPriceTemplates(ctx context.Context, req *connect.Request[v1.ListPriceTemplatesRequest]) (*connect.Response[v1.ListPriceTemplatesResponse], error) {
	templates, err := h.svc.ListPriceTemplates(ctx)
	if err != nil {
		return nil, mapError(err)
	}

	var protoTemplates []*v1.PriceTemplate
	for _, pt := range templates {
		protoTemplates = append(protoTemplates, toProtoPriceTemplate(pt))
	}

	return connect.NewResponse(&v1.ListPriceTemplatesResponse{
		Templates: protoTemplates,
	}), nil
}

func (h *GroupBuyHandler) GetPriceTemplate(ctx context.Context, req *connect.Request[v1.GetPriceTemplateRequest]) (*connect.Response[v1.GetPriceTemplateResponse], error) {
	if err := checkID(req.Msg.TemplateId); err != nil {
		return nil, err
	}
	pt, err := h.svc.GetPriceTemplate(ctx, req.Msg.TemplateId)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.GetPriceTemplateResponse{
		Template: toProtoPriceTemplate(pt),
	}), nil
}

func (h *GroupBuyHandler) UpdatePriceTemplate(ctx context.Context, req *connect.Request[v1.UpdatePriceTemplateRequest]) (*connect.Response[v1.UpdatePriceTemplateResponse], error) {
	if err := checkID(req.Msg.TemplateId); err != nil {
		return nil, err
	}
	rounding := fromProtoRoundingConfig(req.Msg.RoundingConfig)
	rate, err := optionalRate(req.Msg.ExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}

	pt, err := h.svc.UpdatePriceTemplate(ctx, req.Msg.TemplateId, req.Msg.Name, req.Msg.SourceCurrency, rate, rounding)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.UpdatePriceTemplateResponse{
		Template: toProtoPriceTemplate(pt),
	}), nil
}

func (h *GroupBuyHandler) DeletePriceTemplate(ctx context.Context, req *connect.Request[v1.DeletePriceTemplateRequest]) (*connect.Response[v1.DeletePriceTemplateResponse], error) {
	if err := checkID(req.Msg.TemplateId); err != nil {
		return nil, err
	}
	if err := h.svc.DeletePriceTemplate(ctx, req.Msg.TemplateId); err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.DeletePriceTemplateResponse{
		TemplateId: req.Msg.TemplateId,
	}), nil
}
