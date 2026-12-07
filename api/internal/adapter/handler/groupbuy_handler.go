package handler

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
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
	if err := checkIDs(req.Msg.ManagerIds); err != nil {
		return nil, err
	}
	for _, p := range req.Msg.Products {
		if err := checkOptionalID(p.Id); err != nil {
			return nil, err
		}
		for _, s := range p.Specs {
			if err := checkOptionalID(s.Id); err != nil {
				return nil, err
			}
		}
	}
	if err := validateRequired(req.Msg.Title, "title"); err != nil {
		return nil, err
	}
	if err := validateMaxLength(req.Msg.Title, "title", 200); err != nil {
		return nil, err
	}
	if err := validateMaxLength(req.Msg.Description, "description", 5000); err != nil {
		return nil, err
	}
	var deadline *time.Time
	if req.Msg.Deadline != nil {
		t := req.Msg.Deadline.AsTime()
		deadline = &t
	}
	rounding := fromProtoRoundingConfig(req.Msg.RoundingConfig)
	shippingConfigs := make([]*groupbuy.ShippingConfig, 0, len(req.Msg.ShippingConfigs))
	for _, sc := range req.Msg.ShippingConfigs {
		shippingConfigs = append(shippingConfigs, fromProtoShippingConfig(sc))
	}
	products, err := fromProtoProducts(req.Msg.Products)
	if err != nil {
		return nil, mapError(err)
	}
	rate, err := money.ParseRate("exchange_rate", req.Msg.ExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}
	if err := checkOptionalCurrency(req.Msg.SourceCurrency); err != nil {
		return nil, mapError(err)
	}

	gb, err := h.svc.CreateGroupBuy(ctx, req.Msg.Title, req.Msg.Description, products, req.Msg.CoverImageUrl, deadline, shippingConfigs, req.Msg.ManagerIds, rate, rounding, req.Msg.SourceCurrency)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.CreateGroupBuyResponse{
		GroupBuy: toProtoGroupBuy(gb),
	}), nil
}

func (h *GroupBuyHandler) ListGroupBuys(ctx context.Context, req *connect.Request[v1.ListGroupBuysRequest]) (*connect.Response[v1.ListGroupBuysResponse], error) {
	limit := normalizePageSize(int(req.Msg.PageSize))
	offset, err := decodePageToken(req.Msg.PageToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid page_token"))
	}

	gbs, err := h.svc.ListGroupBuys(ctx, limit+1, offset)
	if err != nil {
		return nil, mapError(err)
	}

	nextPageToken := ""
	if len(gbs) > limit {
		gbs = gbs[:limit]
		nextPageToken = encodePageToken(offset + limit)
	}

	var protoGroupBuys []*v1.GroupBuy
	for _, gb := range gbs {
		protoGroupBuys = append(protoGroupBuys, toProtoGroupBuy(gb))
	}

	return connect.NewResponse(&v1.ListGroupBuysResponse{
		GroupBuys:     protoGroupBuys,
		NextPageToken: nextPageToken,
	}), nil
}

func (h *GroupBuyHandler) ListManagerGroupBuys(ctx context.Context, req *connect.Request[v1.ListManagerGroupBuysRequest]) (*connect.Response[v1.ListManagerGroupBuysResponse], error) {
	limit := normalizePageSize(int(req.Msg.PageSize))
	offset, err := decodePageToken(req.Msg.PageToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid page_token"))
	}

	gbs, err := h.svc.ListManagerGroupBuys(ctx, limit+1, offset)
	if err != nil {
		return nil, mapError(err)
	}

	nextPageToken := ""
	if len(gbs) > limit {
		gbs = gbs[:limit]
		nextPageToken = encodePageToken(offset + limit)
	}

	var protoGroupBuys []*v1.GroupBuy
	for _, gb := range gbs {
		protoGroupBuys = append(protoGroupBuys, toProtoGroupBuy(gb))
	}

	return connect.NewResponse(&v1.ListManagerGroupBuysResponse{
		GroupBuys:     protoGroupBuys,
		NextPageToken: nextPageToken,
	}), nil
}

func (h *GroupBuyHandler) GetGroupBuy(ctx context.Context, req *connect.Request[v1.GetGroupBuyRequest]) (*connect.Response[v1.GetGroupBuyResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	gb, err := h.svc.GetGroupBuy(ctx, req.Msg.GroupBuyId)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.GetGroupBuyResponse{
		GroupBuy: toProtoGroupBuy(gb),
		Products: toProtoProducts(gb.Products),
	}), nil
}

func (h *GroupBuyHandler) UpdateGroupBuy(ctx context.Context, req *connect.Request[v1.UpdateGroupBuyRequest]) (*connect.Response[v1.UpdateGroupBuyResponse], error) {
	if err := validateRequired(req.Msg.GroupBuyId, "group_buy_id"); err != nil {
		return nil, err
	}
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	if err := checkIDs(req.Msg.ManagerIds); err != nil {
		return nil, err
	}
	for _, p := range req.Msg.Products {
		if err := checkOptionalID(p.Id); err != nil {
			return nil, err
		}
		for _, s := range p.Specs {
			if err := checkOptionalID(s.Id); err != nil {
				return nil, err
			}
		}
	}
	if err := validateMaxLength(req.Msg.Title, "title", 200); err != nil {
		return nil, err
	}
	if err := validateMaxLength(req.Msg.Description, "description", 5000); err != nil {
		return nil, err
	}
	// Use make to ensure non-nil slices, allowing empty lists to clear data
	status := groupbuy.GroupBuyStatus(req.Msg.Status)

	products, err := fromProtoProducts(req.Msg.Products)
	if err != nil {
		return nil, mapError(err)
	}

	var deadline *time.Time
	if req.Msg.Deadline != nil {
		t := req.Msg.Deadline.AsTime()
		deadline = &t
	}

	shippingConfigs := make([]*groupbuy.ShippingConfig, 0, len(req.Msg.ShippingConfigs))
	for _, sc := range req.Msg.ShippingConfigs {
		shippingConfigs = append(shippingConfigs, fromProtoShippingConfig(sc))
	}

	rounding := fromProtoRoundingConfig(req.Msg.RoundingConfig)
	rate, err := optionalRate(req.Msg.ExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}
	if err := checkOptionalCurrency(req.Msg.SourceCurrency); err != nil {
		return nil, mapError(err)
	}

	gb, err := h.svc.UpdateGroupBuy(ctx, req.Msg.GroupBuyId, req.Msg.Title, req.Msg.Description, status, products, req.Msg.CoverImageUrl, deadline, shippingConfigs, req.Msg.ManagerIds, rate, rounding, req.Msg.SourceCurrency)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.UpdateGroupBuyResponse{
		GroupBuy: toProtoGroupBuy(gb),
	}), nil
}

func (h *GroupBuyHandler) AddProduct(ctx context.Context, req *connect.Request[v1.AddProductRequest]) (*connect.Response[v1.AddProductResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	price, err := money.ParsePrice("price_original", req.Msg.PriceOriginal)
	if err != nil {
		return nil, mapError(err)
	}
	rate, err := money.ParseOptionalRate("exchange_rate", req.Msg.ExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}
	p, err := h.svc.AddProduct(ctx, req.Msg.GroupBuyId, req.Msg.Name, price, rate, req.Msg.Specs)
	if err != nil {
		return nil, mapError(err)
	}

	return connect.NewResponse(&v1.AddProductResponse{
		Product: toProtoProduct(p),
	}), nil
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
