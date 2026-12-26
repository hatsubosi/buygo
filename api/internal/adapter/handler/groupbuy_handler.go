package handler

import (
	"context"
	"strings"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type GroupBuyHandler struct {
	svc    service.GroupBuyServiceInterface
	images image.PublicBase
}

// NewGroupBuyHandler serves the group buy RPCs; images is where uploaded
// images are shown from (BUYGO_IMAGE_PUBLIC_BASE_URL).
func NewGroupBuyHandler(svc service.GroupBuyServiceInterface, images image.PublicBase) *GroupBuyHandler {
	return &GroupBuyHandler{svc: svc, images: images}
}

// Ensure implementation
var _ buygov1connect.GroupBuyServiceHandler = (*GroupBuyHandler)(nil)

func (h *GroupBuyHandler) CreateGroupBuy(ctx context.Context, req *connect.Request[v1.CreateGroupBuyRequest]) (*connect.Response[v1.CreateGroupBuyResponse], error) {
	v, err := h.svc.CreateGroupBuy(ctx, fromProtoSettings(req.Msg.Settings))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateGroupBuyResponse{GroupBuy: toProtoGroupBuy(v, h.images)}), nil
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
		GroupBuy:         toProtoGroupBuy(v, h.images),
		Products:         toProtoProducts(v.GroupBuy.ListedProducts(), h.images),
		ProposedProducts: toProtoProducts(v.GroupBuy.ProposedProducts(v.ViewerID, v.CanManage), h.images),
	}), nil
}

func (h *GroupBuyHandler) ListGroupBuys(ctx context.Context, req *connect.Request[v1.ListGroupBuysRequest]) (*connect.Response[v1.ListGroupBuysResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListGroupBuys(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.GroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoGroupBuy(v, h.images))
	}
	return connect.NewResponse(&v1.ListGroupBuysResponse{GroupBuys: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) ListManagerGroupBuys(ctx context.Context, req *connect.Request[v1.ListManagerGroupBuysRequest]) (*connect.Response[v1.ListManagerGroupBuysResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListManagerGroupBuys(ctx, req.Msg.IncludeArchived, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.ManagerGroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, &v1.ManagerGroupBuy{
			GroupBuy:              toProtoGroupBuy(&v.GroupBuyView, h.images),
			OrderCount:            safeIntToInt32(v.OrderCount),
			ItemQuantity:          safeIntToInt32(v.ItemQuantity),
			PendingPaymentCount:   safeIntToInt32(v.PendingPaymentCount),
			DeliverableOrderCount: safeIntToInt32(v.DeliverableOrderCount),
			PendingProposalCount:  safeIntToInt32(v.PendingProposalCount),
		})
	}
	return connect.NewResponse(&v1.ListManagerGroupBuysResponse{GroupBuys: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) ListAllGroupBuys(ctx context.Context, req *connect.Request[v1.ListAllGroupBuysRequest]) (*connect.Response[v1.ListAllGroupBuysResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListAllGroupBuys(ctx, req.Msg.Query, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.GroupBuy, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoGroupBuy(v, h.images))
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
		GroupBuy:         toProtoGroupBuy(v, h.images),
		RepricedProducts: toProtoProducts(repriced, h.images),
	}), nil
}

func (h *GroupBuyHandler) SetGroupBuyDiscordWebhook(ctx context.Context, req *connect.Request[v1.SetGroupBuyDiscordWebhookRequest]) (*connect.Response[v1.SetGroupBuyDiscordWebhookResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.SetDiscordWebhook(ctx, req.Msg.Id, req.Msg.WebhookUrl)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetGroupBuyDiscordWebhookResponse{GroupBuy: toProtoGroupBuy(v, h.images)}), nil
}

func (h *GroupBuyHandler) SendGroupBuyDiscordTest(ctx context.Context, req *connect.Request[v1.SendGroupBuyDiscordTestRequest]) (*connect.Response[v1.SendGroupBuyDiscordTestResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.SendDiscordTest(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SendGroupBuyDiscordTestResponse{GroupBuy: toProtoGroupBuy(v, h.images)}), nil
}

func (h *GroupBuyHandler) UpdateGroupBuyStatus(ctx context.Context, req *connect.Request[v1.UpdateGroupBuyStatusRequest]) (*connect.Response[v1.UpdateGroupBuyStatusResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateGroupBuyStatus(ctx, req.Msg.Id, fromProtoLifecycleStatus(req.Msg.Status), toTime(req.Msg.NewDeadline), req.Msg.ClearDeadline)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateGroupBuyStatusResponse{GroupBuy: toProtoGroupBuy(v, h.images)}), nil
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
	return connect.NewResponse(&v1.TransferGroupBuyResponse{GroupBuy: toProtoGroupBuy(v, h.images)}), nil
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

func (h *GroupBuyHandler) SetGroupBuyVipRate(ctx context.Context, req *connect.Request[v1.SetGroupBuyVipRateRequest]) (*connect.Response[v1.SetGroupBuyVipRateResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	v, repriced, err := h.svc.SetGroupBuyVipRate(ctx, req.Msg.GroupBuyId, req.Msg.VipExchangeRate)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetGroupBuyVipRateResponse{
		GroupBuy:         toProtoGroupBuy(v, h.images),
		RepricedProducts: toProtoProducts(repriced, h.images),
	}), nil
}

func (h *GroupBuyHandler) ListGroupBuyVips(ctx context.Context, req *connect.Request[v1.ListGroupBuyVipsRequest]) (*connect.Response[v1.ListGroupBuyVipsResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	users, total, err := h.svc.ListGroupBuyVips(ctx, req.Msg.GroupBuyId, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.ListGroupBuyVipsResponse{PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}
	for _, u := range users {
		out.Users = append(out.Users, toProtoUserRef(u))
		if u.Deleted() {
			out.DeletedUserIds = append(out.DeletedUserIds, u.ID)
		}
	}
	return connect.NewResponse(out), nil
}

func (h *GroupBuyHandler) AddGroupBuyVip(ctx context.Context, req *connect.Request[v1.AddGroupBuyVipRequest]) (*connect.Response[v1.AddGroupBuyVipResponse], error) {
	if err := checkIDs([]string{req.Msg.GroupBuyId, req.Msg.UserId}); err != nil {
		return nil, err
	}
	if err := h.svc.AddGroupBuyVip(ctx, req.Msg.GroupBuyId, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddGroupBuyVipResponse{}), nil
}

func (h *GroupBuyHandler) RemoveGroupBuyVip(ctx context.Context, req *connect.Request[v1.RemoveGroupBuyVipRequest]) (*connect.Response[v1.RemoveGroupBuyVipResponse], error) {
	if err := checkIDs([]string{req.Msg.GroupBuyId, req.Msg.UserId}); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveGroupBuyVip(ctx, req.Msg.GroupBuyId, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveGroupBuyVipResponse{}), nil
}

func (h *GroupBuyHandler) AddGroupBuyVipsFromFavorites(ctx context.Context, req *connect.Request[v1.AddGroupBuyVipsFromFavoritesRequest]) (*connect.Response[v1.AddGroupBuyVipsFromFavoritesResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	if err := checkIDs(req.Msg.UserIds); err != nil {
		return nil, err
	}
	if err := h.svc.AddGroupBuyVipsFromFavorites(ctx, req.Msg.GroupBuyId, req.Msg.UserIds); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddGroupBuyVipsFromFavoritesResponse{}), nil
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
	return connect.NewResponse(&v1.AddProductResponse{Product: toProtoProduct(p, h.images)}), nil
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
		out.Products = append(out.Products, toProtoProduct(p, h.images))
	}
	for _, e := range res.Errors {
		out.Errors = append(out.Errors, &v1.BatchItemError{
			ProductIndex: safeIntToInt32(e.ProductIndex), SpecIndex: safeIntToInt32(e.SpecIndex), Field: e.Field, Message: e.Message,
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
	return connect.NewResponse(&v1.UpdateProductResponse{Product: toProtoProduct(p, h.images)}), nil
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

func (h *GroupBuyHandler) ListRateRoundingTemplates(ctx context.Context, req *connect.Request[v1.ListRateRoundingTemplatesRequest]) (*connect.Response[v1.ListRateRoundingTemplatesResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	templates, total, err := h.svc.ListRateRoundingTemplates(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.RateRoundingTemplate, 0, len(templates))
	for _, t := range templates {
		out = append(out, toProtoRateRoundingTemplate(t))
	}
	return connect.NewResponse(&v1.ListRateRoundingTemplatesResponse{Templates: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) CreateRateRoundingTemplate(ctx context.Context, req *connect.Request[v1.CreateRateRoundingTemplateRequest]) (*connect.Response[v1.CreateRateRoundingTemplateResponse], error) {
	t, err := h.svc.CreateRateRoundingTemplate(ctx, fromProtoRateRoundingTemplate(req.Msg.Template))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateRateRoundingTemplateResponse{Template: toProtoRateRoundingTemplate(t)}), nil
}

func (h *GroupBuyHandler) UpdateRateRoundingTemplate(ctx context.Context, req *connect.Request[v1.UpdateRateRoundingTemplateRequest]) (*connect.Response[v1.UpdateRateRoundingTemplateResponse], error) {
	if err := checkID(req.Msg.GetTemplate().GetId()); err != nil {
		return nil, err
	}
	t, err := h.svc.UpdateRateRoundingTemplate(ctx, req.Msg.Template.Id, fromProtoRateRoundingTemplate(req.Msg.Template))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateRateRoundingTemplateResponse{Template: toProtoRateRoundingTemplate(t)}), nil
}

func (h *GroupBuyHandler) DeleteRateRoundingTemplate(ctx context.Context, req *connect.Request[v1.DeleteRateRoundingTemplateRequest]) (*connect.Response[v1.DeleteRateRoundingTemplateResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteRateRoundingTemplate(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteRateRoundingTemplateResponse{}), nil
}

func (h *GroupBuyHandler) ListSpecTemplates(ctx context.Context, req *connect.Request[v1.ListSpecTemplatesRequest]) (*connect.Response[v1.ListSpecTemplatesResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	templates, total, err := h.svc.ListSpecTemplates(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.SpecTemplate, 0, len(templates))
	for _, t := range templates {
		out = append(out, toProtoSpecTemplate(t))
	}
	return connect.NewResponse(&v1.ListSpecTemplatesResponse{Templates: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *GroupBuyHandler) CreateSpecTemplate(ctx context.Context, req *connect.Request[v1.CreateSpecTemplateRequest]) (*connect.Response[v1.CreateSpecTemplateResponse], error) {
	t, err := h.svc.CreateSpecTemplate(ctx, fromProtoSpecTemplate(req.Msg.Template))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateSpecTemplateResponse{Template: toProtoSpecTemplate(t)}), nil
}

func (h *GroupBuyHandler) UpdateSpecTemplate(ctx context.Context, req *connect.Request[v1.UpdateSpecTemplateRequest]) (*connect.Response[v1.UpdateSpecTemplateResponse], error) {
	if err := checkID(req.Msg.GetTemplate().GetId()); err != nil {
		return nil, err
	}
	t, err := h.svc.UpdateSpecTemplate(ctx, req.Msg.Template.Id, fromProtoSpecTemplate(req.Msg.Template))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateSpecTemplateResponse{Template: toProtoSpecTemplate(t)}), nil
}

func (h *GroupBuyHandler) DeleteSpecTemplate(ctx context.Context, req *connect.Request[v1.DeleteSpecTemplateRequest]) (*connect.Response[v1.DeleteSpecTemplateResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteSpecTemplate(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteSpecTemplateResponse{}), nil
}

func (h *GroupBuyHandler) RemindUnpaidGroupBuy(ctx context.Context, req *connect.Request[v1.RemindUnpaidGroupBuyRequest]) (*connect.Response[v1.RemindUnpaidGroupBuyResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	n, err := h.svc.RemindUnpaidGroupBuy(ctx, strings.ToLower(req.Msg.GroupBuyId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemindUnpaidGroupBuyResponse{RecipientCount: safeIntToInt32(n)}), nil
}
