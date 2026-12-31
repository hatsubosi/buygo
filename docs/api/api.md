# Protocol Documentation
<a name="top"></a>

## Table of Contents

- [buygo/v1/common.proto](#buygo_v1_common-proto)
    - [BundleSeen](#buygo-v1-BundleSeen)
    - [Contact](#buygo-v1-Contact)
    - [ErrorDetail](#buygo-v1-ErrorDetail)
    - [FallenPiece](#buygo-v1-FallenPiece)
    - [ManagerInvite](#buygo-v1-ManagerInvite)
    - [OrganizerContact](#buygo-v1-OrganizerContact)
    - [OrganizerContacts](#buygo-v1-OrganizerContacts)
    - [Page](#buygo-v1-Page)
    - [PageInfo](#buygo-v1-PageInfo)
    - [Payment](#buygo-v1-Payment)
    - [PaymentInput](#buygo-v1-PaymentInput)
    - [PaymentSettings](#buygo-v1-PaymentSettings)
    - [PaymentSummary](#buygo-v1-PaymentSummary)
    - [PaymentTotals](#buygo-v1-PaymentTotals)
    - [UserRef](#buygo-v1-UserRef)
  
    - [ContactPlatform](#buygo-v1-ContactPlatform)
    - [ItemVisibility](#buygo-v1-ItemVisibility)
    - [LifecycleStatus](#buygo-v1-LifecycleStatus)
    - [OrganizerContactVisibility](#buygo-v1-OrganizerContactVisibility)
    - [PaymentMethod](#buygo-v1-PaymentMethod)
    - [PaymentRecordStatus](#buygo-v1-PaymentRecordStatus)
    - [PaymentStatus](#buygo-v1-PaymentStatus)
  
- [buygo/v1/event.proto](#buygo_v1_event-proto)
    - [AddEventManagersFromFavoritesRequest](#buygo-v1-AddEventManagersFromFavoritesRequest)
    - [AddEventManagersFromFavoritesResponse](#buygo-v1-AddEventManagersFromFavoritesResponse)
    - [AddMyRegistrationPaymentRequest](#buygo-v1-AddMyRegistrationPaymentRequest)
    - [AddMyRegistrationPaymentResponse](#buygo-v1-AddMyRegistrationPaymentResponse)
    - [AddRegistrationPaymentRequest](#buygo-v1-AddRegistrationPaymentRequest)
    - [AddRegistrationPaymentResponse](#buygo-v1-AddRegistrationPaymentResponse)
    - [AddWalkInRegistrationRequest](#buygo-v1-AddWalkInRegistrationRequest)
    - [AddWalkInRegistrationResponse](#buygo-v1-AddWalkInRegistrationResponse)
    - [AdjustRegistrationRequest](#buygo-v1-AdjustRegistrationRequest)
    - [AdjustRegistrationResponse](#buygo-v1-AdjustRegistrationResponse)
    - [AttendanceInput](#buygo-v1-AttendanceInput)
    - [CancelRegistrationRequest](#buygo-v1-CancelRegistrationRequest)
    - [CancelRegistrationResponse](#buygo-v1-CancelRegistrationResponse)
    - [ConfirmRegistrationPaymentRequest](#buygo-v1-ConfirmRegistrationPaymentRequest)
    - [ConfirmRegistrationPaymentResponse](#buygo-v1-ConfirmRegistrationPaymentResponse)
    - [CreateEventManagerInviteRequest](#buygo-v1-CreateEventManagerInviteRequest)
    - [CreateEventManagerInviteResponse](#buygo-v1-CreateEventManagerInviteResponse)
    - [CreateEventRequest](#buygo-v1-CreateEventRequest)
    - [CreateEventResponse](#buygo-v1-CreateEventResponse)
    - [DeleteEventRequest](#buygo-v1-DeleteEventRequest)
    - [DeleteEventResponse](#buygo-v1-DeleteEventResponse)
    - [DeleteMyRegistrationPaymentRequest](#buygo-v1-DeleteMyRegistrationPaymentRequest)
    - [DeleteMyRegistrationPaymentResponse](#buygo-v1-DeleteMyRegistrationPaymentResponse)
    - [Event](#buygo-v1-Event)
    - [EventDiscount](#buygo-v1-EventDiscount)
    - [EventItem](#buygo-v1-EventItem)
    - [EventItemInput](#buygo-v1-EventItemInput)
    - [EventSettings](#buygo-v1-EventSettings)
    - [GetEventRequest](#buygo-v1-GetEventRequest)
    - [GetEventResponse](#buygo-v1-GetEventResponse)
    - [GetMyEventRegistrationRequest](#buygo-v1-GetMyEventRegistrationRequest)
    - [GetMyEventRegistrationResponse](#buygo-v1-GetMyEventRegistrationResponse)
    - [GetMyRegistrationsRequest](#buygo-v1-GetMyRegistrationsRequest)
    - [GetMyRegistrationsResponse](#buygo-v1-GetMyRegistrationsResponse)
    - [GetRegistrationByCheckinCodeRequest](#buygo-v1-GetRegistrationByCheckinCodeRequest)
    - [GetRegistrationByCheckinCodeResponse](#buygo-v1-GetRegistrationByCheckinCodeResponse)
    - [ItemAttendance](#buygo-v1-ItemAttendance)
    - [ListAllEventsRequest](#buygo-v1-ListAllEventsRequest)
    - [ListAllEventsResponse](#buygo-v1-ListAllEventsResponse)
    - [ListEventRegistrationsRequest](#buygo-v1-ListEventRegistrationsRequest)
    - [ListEventRegistrationsResponse](#buygo-v1-ListEventRegistrationsResponse)
    - [ListEventsRequest](#buygo-v1-ListEventsRequest)
    - [ListEventsResponse](#buygo-v1-ListEventsResponse)
    - [ListManagerEventsRequest](#buygo-v1-ListManagerEventsRequest)
    - [ListManagerEventsResponse](#buygo-v1-ListManagerEventsResponse)
    - [ManagerEvent](#buygo-v1-ManagerEvent)
    - [Registration](#buygo-v1-Registration)
    - [RegistrationItem](#buygo-v1-RegistrationItem)
    - [RegistrationItemInput](#buygo-v1-RegistrationItemInput)
    - [RejectRegistrationPaymentRequest](#buygo-v1-RejectRegistrationPaymentRequest)
    - [RejectRegistrationPaymentResponse](#buygo-v1-RejectRegistrationPaymentResponse)
    - [RemindUnpaidEventRequest](#buygo-v1-RemindUnpaidEventRequest)
    - [RemindUnpaidEventResponse](#buygo-v1-RemindUnpaidEventResponse)
    - [RemoveEventManagerRequest](#buygo-v1-RemoveEventManagerRequest)
    - [RemoveEventManagerResponse](#buygo-v1-RemoveEventManagerResponse)
    - [RemoveRegistrationRequest](#buygo-v1-RemoveRegistrationRequest)
    - [RemoveRegistrationResponse](#buygo-v1-RemoveRegistrationResponse)
    - [RevokeEventManagerInviteRequest](#buygo-v1-RevokeEventManagerInviteRequest)
    - [RevokeEventManagerInviteResponse](#buygo-v1-RevokeEventManagerInviteResponse)
    - [SaveMyRegistrationRequest](#buygo-v1-SaveMyRegistrationRequest)
    - [SaveMyRegistrationResponse](#buygo-v1-SaveMyRegistrationResponse)
    - [SendEventDiscordTestRequest](#buygo-v1-SendEventDiscordTestRequest)
    - [SendEventDiscordTestResponse](#buygo-v1-SendEventDiscordTestResponse)
    - [SetAttendanceRequest](#buygo-v1-SetAttendanceRequest)
    - [SetAttendanceResponse](#buygo-v1-SetAttendanceResponse)
    - [SetEventDiscordWebhookRequest](#buygo-v1-SetEventDiscordWebhookRequest)
    - [SetEventDiscordWebhookResponse](#buygo-v1-SetEventDiscordWebhookResponse)
    - [TransferEventRequest](#buygo-v1-TransferEventRequest)
    - [TransferEventResponse](#buygo-v1-TransferEventResponse)
    - [UpdateEventRequest](#buygo-v1-UpdateEventRequest)
    - [UpdateEventResponse](#buygo-v1-UpdateEventResponse)
    - [UpdateEventStatusRequest](#buygo-v1-UpdateEventStatusRequest)
    - [UpdateEventStatusResponse](#buygo-v1-UpdateEventStatusResponse)
    - [UpdateMyRegistrationPaymentRequest](#buygo-v1-UpdateMyRegistrationPaymentRequest)
    - [UpdateMyRegistrationPaymentResponse](#buygo-v1-UpdateMyRegistrationPaymentResponse)
    - [UpdateWalkInRegistrationRequest](#buygo-v1-UpdateWalkInRegistrationRequest)
    - [UpdateWalkInRegistrationResponse](#buygo-v1-UpdateWalkInRegistrationResponse)
  
    - [EventService](#buygo-v1-EventService)
  
- [buygo/v1/groupbuy.proto](#buygo_v1_groupbuy-proto)
    - [AcceptProposalRequest](#buygo-v1-AcceptProposalRequest)
    - [AcceptProposalResponse](#buygo-v1-AcceptProposalResponse)
    - [AddCostRequest](#buygo-v1-AddCostRequest)
    - [AddCostResponse](#buygo-v1-AddCostResponse)
    - [AddGroupBuyVipRequest](#buygo-v1-AddGroupBuyVipRequest)
    - [AddGroupBuyVipResponse](#buygo-v1-AddGroupBuyVipResponse)
    - [AddGroupBuyVipsFromFavoritesRequest](#buygo-v1-AddGroupBuyVipsFromFavoritesRequest)
    - [AddGroupBuyVipsFromFavoritesResponse](#buygo-v1-AddGroupBuyVipsFromFavoritesResponse)
    - [AddManagersFromFavoritesRequest](#buygo-v1-AddManagersFromFavoritesRequest)
    - [AddManagersFromFavoritesResponse](#buygo-v1-AddManagersFromFavoritesResponse)
    - [AddMyPaymentRequest](#buygo-v1-AddMyPaymentRequest)
    - [AddMyPaymentResponse](#buygo-v1-AddMyPaymentResponse)
    - [AddOrderAdjustmentRequest](#buygo-v1-AddOrderAdjustmentRequest)
    - [AddOrderAdjustmentResponse](#buygo-v1-AddOrderAdjustmentResponse)
    - [AddOrderPaymentRequest](#buygo-v1-AddOrderPaymentRequest)
    - [AddOrderPaymentResponse](#buygo-v1-AddOrderPaymentResponse)
    - [AddProductRequest](#buygo-v1-AddProductRequest)
    - [AddProductResponse](#buygo-v1-AddProductResponse)
    - [AddTrackingNumberRequest](#buygo-v1-AddTrackingNumberRequest)
    - [AddTrackingNumberResponse](#buygo-v1-AddTrackingNumberResponse)
    - [AdjustOrderRequest](#buygo-v1-AdjustOrderRequest)
    - [AdjustOrderResponse](#buygo-v1-AdjustOrderResponse)
    - [AdvanceBundlesRequest](#buygo-v1-AdvanceBundlesRequest)
    - [AdvanceBundlesResponse](#buygo-v1-AdvanceBundlesResponse)
    - [AdvanceStatusRequest](#buygo-v1-AdvanceStatusRequest)
    - [AdvanceStatusResponse](#buygo-v1-AdvanceStatusResponse)
    - [Allocation](#buygo-v1-Allocation)
    - [BatchAddProductsRequest](#buygo-v1-BatchAddProductsRequest)
    - [BatchAddProductsResponse](#buygo-v1-BatchAddProductsResponse)
    - [BatchItemError](#buygo-v1-BatchItemError)
    - [Bundle](#buygo-v1-Bundle)
    - [BundleAdvance](#buygo-v1-BundleAdvance)
    - [BundleCount](#buygo-v1-BundleCount)
    - [BundleInput](#buygo-v1-BundleInput)
    - [BundlePerson](#buygo-v1-BundlePerson)
    - [BundlePiece](#buygo-v1-BundlePiece)
    - [BundleShare](#buygo-v1-BundleShare)
    - [CancelMyBundleRequest](#buygo-v1-CancelMyBundleRequest)
    - [CancelMyBundleResponse](#buygo-v1-CancelMyBundleResponse)
    - [CancelOrderRequest](#buygo-v1-CancelOrderRequest)
    - [CancelOrderResponse](#buygo-v1-CancelOrderResponse)
    - [ChangeBundleOwnerRequest](#buygo-v1-ChangeBundleOwnerRequest)
    - [ChangeBundleOwnerResponse](#buygo-v1-ChangeBundleOwnerResponse)
    - [ConfirmCostShareRequest](#buygo-v1-ConfirmCostShareRequest)
    - [ConfirmCostShareResponse](#buygo-v1-ConfirmCostShareResponse)
    - [ConfirmPaymentRequest](#buygo-v1-ConfirmPaymentRequest)
    - [ConfirmPaymentResponse](#buygo-v1-ConfirmPaymentResponse)
    - [ConvertProposedProductRequest](#buygo-v1-ConvertProposedProductRequest)
    - [ConvertProposedProductResponse](#buygo-v1-ConvertProposedProductResponse)
    - [Cost](#buygo-v1-Cost)
    - [CostInput](#buygo-v1-CostInput)
    - [CostShare](#buygo-v1-CostShare)
    - [CreateGroupBuyRequest](#buygo-v1-CreateGroupBuyRequest)
    - [CreateGroupBuyResponse](#buygo-v1-CreateGroupBuyResponse)
    - [CreateManagerInviteRequest](#buygo-v1-CreateManagerInviteRequest)
    - [CreateManagerInviteResponse](#buygo-v1-CreateManagerInviteResponse)
    - [CreateRateRoundingTemplateRequest](#buygo-v1-CreateRateRoundingTemplateRequest)
    - [CreateRateRoundingTemplateResponse](#buygo-v1-CreateRateRoundingTemplateResponse)
    - [CreateSpecTemplateRequest](#buygo-v1-CreateSpecTemplateRequest)
    - [CreateSpecTemplateResponse](#buygo-v1-CreateSpecTemplateResponse)
    - [DeleteCostRequest](#buygo-v1-DeleteCostRequest)
    - [DeleteCostResponse](#buygo-v1-DeleteCostResponse)
    - [DeleteGroupBuyRequest](#buygo-v1-DeleteGroupBuyRequest)
    - [DeleteGroupBuyResponse](#buygo-v1-DeleteGroupBuyResponse)
    - [DeleteMyPaymentRequest](#buygo-v1-DeleteMyPaymentRequest)
    - [DeleteMyPaymentResponse](#buygo-v1-DeleteMyPaymentResponse)
    - [DeleteOrderAdjustmentRequest](#buygo-v1-DeleteOrderAdjustmentRequest)
    - [DeleteOrderAdjustmentResponse](#buygo-v1-DeleteOrderAdjustmentResponse)
    - [DeleteProductRequest](#buygo-v1-DeleteProductRequest)
    - [DeleteProductResponse](#buygo-v1-DeleteProductResponse)
    - [DeleteRateRoundingTemplateRequest](#buygo-v1-DeleteRateRoundingTemplateRequest)
    - [DeleteRateRoundingTemplateResponse](#buygo-v1-DeleteRateRoundingTemplateResponse)
    - [DeleteSpecTemplateRequest](#buygo-v1-DeleteSpecTemplateRequest)
    - [DeleteSpecTemplateResponse](#buygo-v1-DeleteSpecTemplateResponse)
    - [DeleteTrackingNumberRequest](#buygo-v1-DeleteTrackingNumberRequest)
    - [DeleteTrackingNumberResponse](#buygo-v1-DeleteTrackingNumberResponse)
    - [DesiredQuantity](#buygo-v1-DesiredQuantity)
    - [FailBundleRequest](#buygo-v1-FailBundleRequest)
    - [FailBundleResponse](#buygo-v1-FailBundleResponse)
    - [FailOrderItemRequest](#buygo-v1-FailOrderItemRequest)
    - [FailOrderItemResponse](#buygo-v1-FailOrderItemResponse)
    - [FailSpecItemsRequest](#buygo-v1-FailSpecItemsRequest)
    - [FailSpecItemsResponse](#buygo-v1-FailSpecItemsResponse)
    - [GetGroupBuyRequest](#buygo-v1-GetGroupBuyRequest)
    - [GetGroupBuyResponse](#buygo-v1-GetGroupBuyResponse)
    - [GetMyGroupBuyOrderRequest](#buygo-v1-GetMyGroupBuyOrderRequest)
    - [GetMyGroupBuyOrderResponse](#buygo-v1-GetMyGroupBuyOrderResponse)
    - [GetMyOrdersRequest](#buygo-v1-GetMyOrdersRequest)
    - [GetMyOrdersResponse](#buygo-v1-GetMyOrdersResponse)
    - [GetOrderByPickupCodeRequest](#buygo-v1-GetOrderByPickupCodeRequest)
    - [GetOrderByPickupCodeResponse](#buygo-v1-GetOrderByPickupCodeResponse)
    - [GetOrderRequest](#buygo-v1-GetOrderRequest)
    - [GetOrderResponse](#buygo-v1-GetOrderResponse)
    - [GetProfitSummaryRequest](#buygo-v1-GetProfitSummaryRequest)
    - [GetProfitSummaryResponse](#buygo-v1-GetProfitSummaryResponse)
    - [GetSpecSummaryRequest](#buygo-v1-GetSpecSummaryRequest)
    - [GetSpecSummaryResponse](#buygo-v1-GetSpecSummaryResponse)
    - [GroupBuy](#buygo-v1-GroupBuy)
    - [GroupBuySettings](#buygo-v1-GroupBuySettings)
    - [ListAllGroupBuysRequest](#buygo-v1-ListAllGroupBuysRequest)
    - [ListAllGroupBuysResponse](#buygo-v1-ListAllGroupBuysResponse)
    - [ListBundlesRequest](#buygo-v1-ListBundlesRequest)
    - [ListBundlesResponse](#buygo-v1-ListBundlesResponse)
    - [ListCostsRequest](#buygo-v1-ListCostsRequest)
    - [ListCostsResponse](#buygo-v1-ListCostsResponse)
    - [ListGroupBuyOrdersRequest](#buygo-v1-ListGroupBuyOrdersRequest)
    - [ListGroupBuyOrdersResponse](#buygo-v1-ListGroupBuyOrdersResponse)
    - [ListGroupBuyOrdersResponse.FilterCountsEntry](#buygo-v1-ListGroupBuyOrdersResponse-FilterCountsEntry)
    - [ListGroupBuyVipsRequest](#buygo-v1-ListGroupBuyVipsRequest)
    - [ListGroupBuyVipsResponse](#buygo-v1-ListGroupBuyVipsResponse)
    - [ListGroupBuysRequest](#buygo-v1-ListGroupBuysRequest)
    - [ListGroupBuysResponse](#buygo-v1-ListGroupBuysResponse)
    - [ListManagerGroupBuysRequest](#buygo-v1-ListManagerGroupBuysRequest)
    - [ListManagerGroupBuysResponse](#buygo-v1-ListManagerGroupBuysResponse)
    - [ListMyProposalsRequest](#buygo-v1-ListMyProposalsRequest)
    - [ListMyProposalsResponse](#buygo-v1-ListMyProposalsResponse)
    - [ListPastBundlesRequest](#buygo-v1-ListPastBundlesRequest)
    - [ListPastBundlesResponse](#buygo-v1-ListPastBundlesResponse)
    - [ListProposalsRequest](#buygo-v1-ListProposalsRequest)
    - [ListProposalsResponse](#buygo-v1-ListProposalsResponse)
    - [ListRateRoundingTemplatesRequest](#buygo-v1-ListRateRoundingTemplatesRequest)
    - [ListRateRoundingTemplatesResponse](#buygo-v1-ListRateRoundingTemplatesResponse)
    - [ListSpecTemplatesRequest](#buygo-v1-ListSpecTemplatesRequest)
    - [ListSpecTemplatesResponse](#buygo-v1-ListSpecTemplatesResponse)
    - [ManagerGroupBuy](#buygo-v1-ManagerGroupBuy)
    - [MarkOrderDeliveredRequest](#buygo-v1-MarkOrderDeliveredRequest)
    - [MarkOrderDeliveredResponse](#buygo-v1-MarkOrderDeliveredResponse)
    - [MoveBundleItemRequest](#buygo-v1-MoveBundleItemRequest)
    - [MoveBundleItemResponse](#buygo-v1-MoveBundleItemResponse)
    - [NewBundle](#buygo-v1-NewBundle)
    - [OpenBundleRequest](#buygo-v1-OpenBundleRequest)
    - [OpenBundleResponse](#buygo-v1-OpenBundleResponse)
    - [Order](#buygo-v1-Order)
    - [OrderAdjustment](#buygo-v1-OrderAdjustment)
    - [OrderCostShare](#buygo-v1-OrderCostShare)
    - [OrderItem](#buygo-v1-OrderItem)
    - [OwnedBundle](#buygo-v1-OwnedBundle)
    - [PastBundle](#buygo-v1-PastBundle)
    - [PastPiece](#buygo-v1-PastPiece)
    - [Pickup](#buygo-v1-Pickup)
    - [PickupOption](#buygo-v1-PickupOption)
    - [PieceCount](#buygo-v1-PieceCount)
    - [PreviewAdvanceRequest](#buygo-v1-PreviewAdvanceRequest)
    - [PreviewAdvanceResponse](#buygo-v1-PreviewAdvanceResponse)
    - [PreviewBundleChangeRequest](#buygo-v1-PreviewBundleChangeRequest)
    - [PreviewBundleChangeResponse](#buygo-v1-PreviewBundleChangeResponse)
    - [PreviewCostShareRequest](#buygo-v1-PreviewCostShareRequest)
    - [PreviewCostShareResponse](#buygo-v1-PreviewCostShareResponse)
    - [Product](#buygo-v1-Product)
    - [ProductBundle](#buygo-v1-ProductBundle)
    - [ProductInput](#buygo-v1-ProductInput)
    - [ProductSpec](#buygo-v1-ProductSpec)
    - [Proposal](#buygo-v1-Proposal)
    - [ProposalInput](#buygo-v1-ProposalInput)
    - [ProposeProductRequest](#buygo-v1-ProposeProductRequest)
    - [ProposeProductResponse](#buygo-v1-ProposeProductResponse)
    - [ProxySettings](#buygo-v1-ProxySettings)
    - [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate)
    - [RejectPaymentRequest](#buygo-v1-RejectPaymentRequest)
    - [RejectPaymentResponse](#buygo-v1-RejectPaymentResponse)
    - [RejectProposalRequest](#buygo-v1-RejectProposalRequest)
    - [RejectProposalResponse](#buygo-v1-RejectProposalResponse)
    - [RemindUnpaidGroupBuyRequest](#buygo-v1-RemindUnpaidGroupBuyRequest)
    - [RemindUnpaidGroupBuyResponse](#buygo-v1-RemindUnpaidGroupBuyResponse)
    - [RemoveGroupBuyVipRequest](#buygo-v1-RemoveGroupBuyVipRequest)
    - [RemoveGroupBuyVipResponse](#buygo-v1-RemoveGroupBuyVipResponse)
    - [RemoveManagerRequest](#buygo-v1-RemoveManagerRequest)
    - [RemoveManagerResponse](#buygo-v1-RemoveManagerResponse)
    - [RepriceOrdersRequest](#buygo-v1-RepriceOrdersRequest)
    - [RepriceOrdersResponse](#buygo-v1-RepriceOrdersResponse)
    - [RepriceRow](#buygo-v1-RepriceRow)
    - [RevokeManagerInviteRequest](#buygo-v1-RevokeManagerInviteRequest)
    - [RevokeManagerInviteResponse](#buygo-v1-RevokeManagerInviteResponse)
    - [Rounding](#buygo-v1-Rounding)
    - [SaveMyOrderRequest](#buygo-v1-SaveMyOrderRequest)
    - [SaveMyOrderResponse](#buygo-v1-SaveMyOrderResponse)
    - [SendGroupBuyDiscordTestRequest](#buygo-v1-SendGroupBuyDiscordTestRequest)
    - [SendGroupBuyDiscordTestResponse](#buygo-v1-SendGroupBuyDiscordTestResponse)
    - [SetGroupBuyDiscordWebhookRequest](#buygo-v1-SetGroupBuyDiscordWebhookRequest)
    - [SetGroupBuyDiscordWebhookResponse](#buygo-v1-SetGroupBuyDiscordWebhookResponse)
    - [SetGroupBuyVipRateRequest](#buygo-v1-SetGroupBuyVipRateRequest)
    - [SetGroupBuyVipRateResponse](#buygo-v1-SetGroupBuyVipRateResponse)
    - [SetOrderPickupRequest](#buygo-v1-SetOrderPickupRequest)
    - [SetOrderPickupResponse](#buygo-v1-SetOrderPickupResponse)
    - [SpecInput](#buygo-v1-SpecInput)
    - [SpecQuantity](#buygo-v1-SpecQuantity)
    - [SpecSummaryRow](#buygo-v1-SpecSummaryRow)
    - [SpecTemplate](#buygo-v1-SpecTemplate)
    - [StatusQuantity](#buygo-v1-StatusQuantity)
    - [TrackingNumber](#buygo-v1-TrackingNumber)
    - [TransferGroupBuyRequest](#buygo-v1-TransferGroupBuyRequest)
    - [TransferGroupBuyResponse](#buygo-v1-TransferGroupBuyResponse)
    - [UnconfirmCostShareRequest](#buygo-v1-UnconfirmCostShareRequest)
    - [UnconfirmCostShareResponse](#buygo-v1-UnconfirmCostShareResponse)
    - [UpdateCostRequest](#buygo-v1-UpdateCostRequest)
    - [UpdateCostResponse](#buygo-v1-UpdateCostResponse)
    - [UpdateGroupBuyRequest](#buygo-v1-UpdateGroupBuyRequest)
    - [UpdateGroupBuyResponse](#buygo-v1-UpdateGroupBuyResponse)
    - [UpdateGroupBuyStatusRequest](#buygo-v1-UpdateGroupBuyStatusRequest)
    - [UpdateGroupBuyStatusResponse](#buygo-v1-UpdateGroupBuyStatusResponse)
    - [UpdateMyPaymentRequest](#buygo-v1-UpdateMyPaymentRequest)
    - [UpdateMyPaymentResponse](#buygo-v1-UpdateMyPaymentResponse)
    - [UpdateMyPickupRequest](#buygo-v1-UpdateMyPickupRequest)
    - [UpdateMyPickupResponse](#buygo-v1-UpdateMyPickupResponse)
    - [UpdateMyProposalRequest](#buygo-v1-UpdateMyProposalRequest)
    - [UpdateMyProposalResponse](#buygo-v1-UpdateMyProposalResponse)
    - [UpdateOrderAdjustmentRequest](#buygo-v1-UpdateOrderAdjustmentRequest)
    - [UpdateOrderAdjustmentResponse](#buygo-v1-UpdateOrderAdjustmentResponse)
    - [UpdateProductRequest](#buygo-v1-UpdateProductRequest)
    - [UpdateProductResponse](#buygo-v1-UpdateProductResponse)
    - [UpdateRateRoundingTemplateRequest](#buygo-v1-UpdateRateRoundingTemplateRequest)
    - [UpdateRateRoundingTemplateResponse](#buygo-v1-UpdateRateRoundingTemplateResponse)
    - [UpdateSpecTemplateRequest](#buygo-v1-UpdateSpecTemplateRequest)
    - [UpdateSpecTemplateResponse](#buygo-v1-UpdateSpecTemplateResponse)
    - [UpdateTrackingNumberRequest](#buygo-v1-UpdateTrackingNumberRequest)
    - [UpdateTrackingNumberResponse](#buygo-v1-UpdateTrackingNumberResponse)
    - [WithdrawMyProposalRequest](#buygo-v1-WithdrawMyProposalRequest)
    - [WithdrawMyProposalResponse](#buygo-v1-WithdrawMyProposalResponse)
  
    - [BundleOpening](#buygo-v1-BundleOpening)
    - [CostKind](#buygo-v1-CostKind)
    - [OrderFilter](#buygo-v1-OrderFilter)
    - [OrderItemStatus](#buygo-v1-OrderItemStatus)
    - [PaymentTiming](#buygo-v1-PaymentTiming)
    - [PickupInfoMode](#buygo-v1-PickupInfoMode)
    - [PickupTiming](#buygo-v1-PickupTiming)
    - [PickupType](#buygo-v1-PickupType)
    - [PricingMode](#buygo-v1-PricingMode)
    - [ProposalStatus](#buygo-v1-ProposalStatus)
    - [ProxyFeeKind](#buygo-v1-ProxyFeeKind)
    - [RoundingMethod](#buygo-v1-RoundingMethod)
    - [SplitMethod](#buygo-v1-SplitMethod)
  
    - [GroupBuyService](#buygo-v1-GroupBuyService)
  
- [buygo/v1/upload.proto](#buygo_v1_upload-proto)
    - [UploadImageRequest](#buygo-v1-UploadImageRequest)
    - [UploadImageResponse](#buygo-v1-UploadImageResponse)
  
    - [ImagePurpose](#buygo-v1-ImagePurpose)
  
    - [UploadService](#buygo-v1-UploadService)
  
- [buygo/v1/user.proto](#buygo_v1_user-proto)
    - [AcceptManagerInviteRequest](#buygo-v1-AcceptManagerInviteRequest)
    - [AcceptManagerInviteResponse](#buygo-v1-AcceptManagerInviteResponse)
    - [AccessToken](#buygo-v1-AccessToken)
    - [AddFavoriteManagerRequest](#buygo-v1-AddFavoriteManagerRequest)
    - [AddFavoriteManagerResponse](#buygo-v1-AddFavoriteManagerResponse)
    - [AddFavoriteVipRequest](#buygo-v1-AddFavoriteVipRequest)
    - [AddFavoriteVipResponse](#buygo-v1-AddFavoriteVipResponse)
    - [AdminUser](#buygo-v1-AdminUser)
    - [Announcement](#buygo-v1-Announcement)
    - [ConfirmEmailRequest](#buygo-v1-ConfirmEmailRequest)
    - [ConfirmEmailResponse](#buygo-v1-ConfirmEmailResponse)
    - [CreateAccessTokenRequest](#buygo-v1-CreateAccessTokenRequest)
    - [CreateAccessTokenResponse](#buygo-v1-CreateAccessTokenResponse)
    - [CreateAnnouncementRequest](#buygo-v1-CreateAnnouncementRequest)
    - [CreateAnnouncementResponse](#buygo-v1-CreateAnnouncementResponse)
    - [DeleteAnnouncementRequest](#buygo-v1-DeleteAnnouncementRequest)
    - [DeleteAnnouncementResponse](#buygo-v1-DeleteAnnouncementResponse)
    - [DeleteMeRequest](#buygo-v1-DeleteMeRequest)
    - [DeleteMeResponse](#buygo-v1-DeleteMeResponse)
    - [DeletionBlocker](#buygo-v1-DeletionBlocker)
    - [GetHomeFeaturedRequest](#buygo-v1-GetHomeFeaturedRequest)
    - [GetHomeFeaturedResponse](#buygo-v1-GetHomeFeaturedResponse)
    - [GetManagerInviteRequest](#buygo-v1-GetManagerInviteRequest)
    - [GetManagerInviteResponse](#buygo-v1-GetManagerInviteResponse)
    - [GetMeRequest](#buygo-v1-GetMeRequest)
    - [GetMeResponse](#buygo-v1-GetMeResponse)
    - [GetMyDeletionBlockersRequest](#buygo-v1-GetMyDeletionBlockersRequest)
    - [GetMyDeletionBlockersResponse](#buygo-v1-GetMyDeletionBlockersResponse)
    - [GetMyTodosRequest](#buygo-v1-GetMyTodosRequest)
    - [GetMyTodosResponse](#buygo-v1-GetMyTodosResponse)
    - [ListAccessTokensRequest](#buygo-v1-ListAccessTokensRequest)
    - [ListAccessTokensResponse](#buygo-v1-ListAccessTokensResponse)
    - [ListAnnouncementsRequest](#buygo-v1-ListAnnouncementsRequest)
    - [ListAnnouncementsResponse](#buygo-v1-ListAnnouncementsResponse)
    - [ListFavoriteManagersRequest](#buygo-v1-ListFavoriteManagersRequest)
    - [ListFavoriteManagersResponse](#buygo-v1-ListFavoriteManagersResponse)
    - [ListFavoriteVipsRequest](#buygo-v1-ListFavoriteVipsRequest)
    - [ListFavoriteVipsResponse](#buygo-v1-ListFavoriteVipsResponse)
    - [ListUsersRequest](#buygo-v1-ListUsersRequest)
    - [ListUsersResponse](#buygo-v1-ListUsersResponse)
    - [LookupUserRequest](#buygo-v1-LookupUserRequest)
    - [LookupUserResponse](#buygo-v1-LookupUserResponse)
    - [Me](#buygo-v1-Me)
    - [RemoveFavoriteManagerRequest](#buygo-v1-RemoveFavoriteManagerRequest)
    - [RemoveFavoriteManagerResponse](#buygo-v1-RemoveFavoriteManagerResponse)
    - [RemoveFavoriteVipRequest](#buygo-v1-RemoveFavoriteVipRequest)
    - [RemoveFavoriteVipResponse](#buygo-v1-RemoveFavoriteVipResponse)
    - [RequestEmailConfirmationRequest](#buygo-v1-RequestEmailConfirmationRequest)
    - [RequestEmailConfirmationResponse](#buygo-v1-RequestEmailConfirmationResponse)
    - [RevokeAccessTokenRequest](#buygo-v1-RevokeAccessTokenRequest)
    - [RevokeAccessTokenResponse](#buygo-v1-RevokeAccessTokenResponse)
    - [SetUserSuspendedRequest](#buygo-v1-SetUserSuspendedRequest)
    - [SetUserSuspendedResponse](#buygo-v1-SetUserSuspendedResponse)
    - [Todo](#buygo-v1-Todo)
    - [TurnOffNotificationsRequest](#buygo-v1-TurnOffNotificationsRequest)
    - [TurnOffNotificationsResponse](#buygo-v1-TurnOffNotificationsResponse)
    - [UnlinkIdentityRequest](#buygo-v1-UnlinkIdentityRequest)
    - [UnlinkIdentityResponse](#buygo-v1-UnlinkIdentityResponse)
    - [UpdateAnnouncementRequest](#buygo-v1-UpdateAnnouncementRequest)
    - [UpdateAnnouncementResponse](#buygo-v1-UpdateAnnouncementResponse)
    - [UpdateMeRequest](#buygo-v1-UpdateMeRequest)
    - [UpdateMeResponse](#buygo-v1-UpdateMeResponse)
    - [UpdateNotificationSettingsRequest](#buygo-v1-UpdateNotificationSettingsRequest)
    - [UpdateNotificationSettingsResponse](#buygo-v1-UpdateNotificationSettingsResponse)
    - [UpdateUserRoleRequest](#buygo-v1-UpdateUserRoleRequest)
    - [UpdateUserRoleResponse](#buygo-v1-UpdateUserRoleResponse)
  
    - [DeletionBlockerKind](#buygo-v1-DeletionBlockerKind)
    - [LoginProvider](#buygo-v1-LoginProvider)
    - [ManagerInviteKind](#buygo-v1-ManagerInviteKind)
    - [NotificationClass](#buygo-v1-NotificationClass)
    - [TodoKind](#buygo-v1-TodoKind)
    - [UserRole](#buygo-v1-UserRole)
  
    - [UserService](#buygo-v1-UserService)
  
- [Scalar Value Types](#scalar-value-types)



<a name="buygo_v1_common-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## buygo/v1/common.proto



<a name="buygo-v1-BundleSeen"></a>

### BundleSeen
A bundle as a manager saw it: who pays, for what and how much (BD-33).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |
| owner_user_id | [string](#string) |  |  |
| settled | [bool](#bool) |  |  |
| fallen | [FallenPiece](#buygo-v1-FallenPiece) | repeated | What falls, or fell, to the owner: each piece once, none with 0; the order does not matter. |
| fall_amount | [int64](#int64) |  | as Bundle.fall_amount |
| owner_name | [string](#string) |  | only in answers; ignored in requests |






<a name="buygo-v1-Contact"></a>

### Contact
How the organizer reaches a member. Required on every order and registration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| platform | [ContactPlatform](#buygo-v1-ContactPlatform) |  |  |
| handle | [string](#string) |  |  |
| note | [string](#string) |  | Optional free-text note from the member. |






<a name="buygo-v1-ErrorDetail"></a>

### ErrorDetail
Attached to Connect errors as an error detail so clients can react without parsing text.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| reason | [string](#string) |  | Stable machine-readable reason. The full list: QUANTITY_EXCEEDED not enough left of a spec or event item, or not enough in the source status when advancing (spec_id / event_item_id, remaining) PER_PERSON_LIMIT over the per-person limit of a spec (spec_id) BELOW_LOCKED wanted quantity is below what is already ordered (spec_id) NOT_OPEN the group buy or event is not open NOT_MODIFIABLE the event does not allow registrants to modify HAS_CONFIRMED_PAYMENT cannot cancel or remove: a confirmed payment exists BELOW_ATTENDED cannot reduce, drop, cancel or remove: seats already checked in HAS_CONFIRMED_SHARE cannot cancel or edit: a confirmed cost share exists NOTICE_REQUIRED the notice must be agreed to PICKUP_REQUIRED a pickup choice is required INVITE_UNUSABLE the invite is expired, revoked or already used DELETION_BLOCKED the caller cannot delete themselves yet; see GetMyDeletionBlockers SUSPENDED the caller is suspended CONFLICT the data changed underneath the request; safe to retry once BUNDLE_SETTLED the bundle is settled: its claims no longer change (bundle_id) BUNDLE_LIMIT the product has as many bundles as it may BUNDLE_OWNER the owner of a bundle cannot do this (bundle_id) |
| spec_id | [string](#string) |  | Set when the error is about one spec or one event item. |
| event_item_id | [string](#string) |  |  |
| remaining | [int32](#int32) |  | For QUANTITY_EXCEEDED: how many are still available. |
| bundle_id | [string](#string) |  | Set when the error is about one opened bundle. |
| bundles | [BundleSeen](#buygo-v1-BundleSeen) | repeated | With CONFLICT, from a manager&#39;s write of a bundle: the bundles that are no longer what the request says the manager saw, as they are now. What was confirmed no longer holds: show it again, do not resend. The detail carries the bundle as locked; the amounts of a preview are not in it. |






<a name="buygo-v1-FallenPiece"></a>

### FallenPiece



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |






<a name="buygo-v1-ManagerInvite"></a>

### ManagerInvite
A manager invite link for a group buy or an event. Each link can be used once.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| revoked | [bool](#bool) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| used_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Set once someone has accepted the invite. |
| used_by | [UserRef](#buygo-v1-UserRef) |  |  |






<a name="buygo-v1-OrganizerContact"></a>

### OrganizerContact
One way to reach the people who run a group buy or an event.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| label | [string](#string) |  | Whom or what this reaches, for example &#34;小安&#34;. Required, at most 50 characters. |
| platform | [ContactPlatform](#buygo-v1-ContactPlatform) |  | Required. |
| handle | [string](#string) |  | Required, at most 100 characters. |






<a name="buygo-v1-OrganizerContacts"></a>

### OrganizerContacts
How to reach the organizer (GB-23, EV-05). Returned to the creator, managers, sysadmins and
whoever the visibility includes; unset for everyone else and in list responses.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| contacts | [OrganizerContact](#buygo-v1-OrganizerContact) | repeated | At most 5, in display order. |
| visibility | [OrganizerContactVisibility](#buygo-v1-OrganizerContactVisibility) |  |  |






<a name="buygo-v1-Page"></a>

### Page



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| limit | [int32](#int32) |  | Maximum number of rows to return. 0 means the server default (50). Capped at 200. A negative limit is rejected with InvalidArgument. |
| offset | [int32](#int32) |  | Rows to skip. A negative offset is rejected with InvalidArgument. |






<a name="buygo-v1-PageInfo"></a>

### PageInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| total | [int32](#int32) |  | Total number of rows matching the request, ignoring limit and offset. |






<a name="buygo-v1-Payment"></a>

### Payment
One payment record. An order or registration can have many.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| method | [PaymentMethod](#buygo-v1-PaymentMethod) |  |  |
| account_last5 | [string](#string) |  | Last five digits of the paying account. Set for transfers; empty on a transfer once it was cleared, 90 days after the group buy or event was archived (GB-22, EV-04). |
| amount | [int64](#int64) |  | Negative only for refunds recorded by a manager. |
| paid_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| status | [PaymentRecordStatus](#buygo-v1-PaymentRecordStatus) |  |  |
| reject_reason | [string](#string) |  |  |
| confirmed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| recorded_by_manager | [bool](#bool) |  | True when a manager recorded this payment on the member&#39;s behalf. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-PaymentInput"></a>

### PaymentInput
What a member or manager submits to create or edit a payment record.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| method | [PaymentMethod](#buygo-v1-PaymentMethod) |  |  |
| account_last5 | [string](#string) |  | Exactly five digits for transfers. Ignored (stored empty) for cash. |
| amount | [int64](#int64) |  | Greater than 0 when a member submits it. Managers may record a negative refund. |
| paid_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Required and not later than now. |






<a name="buygo-v1-PaymentSettings"></a>

### PaymentSettings
Which payment methods a group buy or event accepts.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cash_enabled | [bool](#bool) |  |  |
| transfer_enabled | [bool](#bool) |  |  |
| transfer_instructions | [string](#string) |  | Shown to members when they report a transfer. Returned only to the creator, managers, sysadmins and callers who have an order or registration there; empty for everyone else and in list responses (rule GB-19). |






<a name="buygo-v1-PaymentSummary"></a>

### PaymentSummary
Server-computed money summary for an order or registration.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payable | [int64](#int64) |  |  |
| confirmed_amount | [int64](#int64) |  | Sum of confirmed payment records. |
| pending_amount | [int64](#int64) |  | Sum of pending payment records. |
| difference | [int64](#int64) |  | payable - confirmed_amount. Positive: member still owes. Negative: organizer owes a refund. |
| status | [PaymentStatus](#buygo-v1-PaymentStatus) |  |  |






<a name="buygo-v1-PaymentTotals"></a>

### PaymentTotals
Money totals over every order of a group buy or every registration of an event (PY-15), for
the people who run it. They ignore the list&#39;s query, filters and paging.
confirmed_amount &#43; unpaid_amount - overpaid_amount = payable_total.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| pending_count | [int32](#int32) |  | Pending payment records waiting for a manager. Rejected records are not counted. |
| pending_amount | [int64](#int64) |  | Sum of the pending records. Not part of confirmed_amount; the people it comes from are still inside unpaid_count until it is confirmed. |
| confirmed_amount | [int64](#int64) |  | Sum of confirmed payment records; refunds recorded by a manager count as negative. |
| unpaid_count | [int32](#int32) |  | Orders or registrations whose difference is above 0, and the sum of those differences. |
| unpaid_amount | [int64](#int64) |  |  |
| overpaid_count | [int32](#int32) |  | Orders or registrations whose difference is below 0 (shown as 應退), and the sum of what is owed back, as a positive number. |
| overpaid_amount | [int64](#int64) |  |  |
| payable_total | [int64](#int64) |  | Sum of payable. |






<a name="buygo-v1-UserRef"></a>

### UserRef
A user as shown to other people.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| display_name | [string](#string) |  |  |
| avatar_url | [string](#string) |  |  |





 


<a name="buygo-v1-ContactPlatform"></a>

### ContactPlatform


| Name | Number | Description |
| ---- | ------ | ----------- |
| CONTACT_PLATFORM_UNSPECIFIED | 0 |  |
| CONTACT_PLATFORM_LINE | 1 |  |
| CONTACT_PLATFORM_DISCORD | 2 |  |
| CONTACT_PLATFORM_PLURK | 3 |  |
| CONTACT_PLATFORM_OTHER | 4 |  |



<a name="buygo-v1-ItemVisibility"></a>

### ItemVisibility
Who can see a group buy or an event (GB-25, EV-07).

| Name | Number | Description |
| ---- | ------ | ----------- |
| ITEM_VISIBILITY_UNSPECIFIED | 0 | Saved as EVERYONE. |
| ITEM_VISIBILITY_EVERYONE | 1 | Listed on the home page and readable without signing in. |
| ITEM_VISIBILITY_SIGNED_IN | 2 | Never listed on the home page, for anyone. Readable by every signed-in person who has the link; a guest who opens the link is answered UNAUTHENTICATED (only for an open or closed one; a draft or archived one stays NOT_FOUND for a guest), and nothing of it is returned. |



<a name="buygo-v1-LifecycleStatus"></a>

### LifecycleStatus
Lifecycle shared by group buys and events.

| Name | Number | Description |
| ---- | ------ | ----------- |
| LIFECYCLE_STATUS_UNSPECIFIED | 0 |  |
| LIFECYCLE_STATUS_DRAFT | 1 |  |
| LIFECYCLE_STATUS_OPEN | 2 |  |
| LIFECYCLE_STATUS_CLOSED | 3 |  |
| LIFECYCLE_STATUS_ARCHIVED | 4 |  |



<a name="buygo-v1-OrganizerContactVisibility"></a>

### OrganizerContactVisibility


| Name | Number | Description |
| ---- | ------ | ----------- |
| ORGANIZER_CONTACT_VISIBILITY_UNSPECIFIED | 0 | Saved as PARTICIPANTS. |
| ORGANIZER_CONTACT_VISIBILITY_PARTICIPANTS | 1 | Only those who have an order or registration there, besides the managers. |
| ORGANIZER_CONTACT_VISIBILITY_EVERYONE | 2 | Everyone who can open the group buy or event, guests included. |



<a name="buygo-v1-PaymentMethod"></a>

### PaymentMethod


| Name | Number | Description |
| ---- | ------ | ----------- |
| PAYMENT_METHOD_UNSPECIFIED | 0 |  |
| PAYMENT_METHOD_CASH | 1 |  |
| PAYMENT_METHOD_TRANSFER | 2 |  |



<a name="buygo-v1-PaymentRecordStatus"></a>

### PaymentRecordStatus
State of one payment record.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PAYMENT_RECORD_STATUS_UNSPECIFIED | 0 |  |
| PAYMENT_RECORD_STATUS_PENDING | 1 |  |
| PAYMENT_RECORD_STATUS_CONFIRMED | 2 |  |
| PAYMENT_RECORD_STATUS_REJECTED | 3 |  |



<a name="buygo-v1-PaymentStatus"></a>

### PaymentStatus
Derived state of an order or registration. Never stored.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PAYMENT_STATUS_UNSPECIFIED | 0 |  |
| PAYMENT_STATUS_UNPAID | 1 |  |
| PAYMENT_STATUS_PARTIAL | 2 |  |
| PAYMENT_STATUS_PAID | 3 |  |
| PAYMENT_STATUS_OVERPAID | 4 |  |


 

 

 



<a name="buygo_v1_event-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## buygo/v1/event.proto



<a name="buygo-v1-AddEventManagersFromFavoritesRequest"></a>

### AddEventManagersFromFavoritesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| user_ids | [string](#string) | repeated | 1 to 50 ids. |






<a name="buygo-v1-AddEventManagersFromFavoritesResponse"></a>

### AddEventManagersFromFavoritesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| managers | [UserRef](#buygo-v1-UserRef) | repeated | All managers after the change. |






<a name="buygo-v1-AddMyRegistrationPaymentRequest"></a>

### AddMyRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-AddMyRegistrationPaymentResponse"></a>

### AddMyRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-AddRegistrationPaymentRequest"></a>

### AddRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-AddRegistrationPaymentResponse"></a>

### AddRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-AddWalkInRegistrationRequest"></a>

### AddWalkInRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| name | [string](#string) |  | 1 to 50 characters once the spaces around it are trimmed. |
| items | [RegistrationItemInput](#buygo-v1-RegistrationItemInput) | repeated | At least one. |
| note | [string](#string) |  | At most 500 characters. |






<a name="buygo-v1-AddWalkInRegistrationResponse"></a>

### AddWalkInRegistrationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-AdjustRegistrationRequest"></a>

### AdjustRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |
| items | [RegistrationItemInput](#buygo-v1-RegistrationItemInput) | repeated |  |
| contact | [Contact](#buygo-v1-Contact) |  | Required only when this creates the registration. |






<a name="buygo-v1-AdjustRegistrationResponse"></a>

### AdjustRegistrationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-AttendanceInput"></a>

### AttendanceInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_item_id | [string](#string) |  |  |
| attended_quantity | [int32](#int32) |  |  |
| expected_attended_quantity | [int32](#int32) |  | The value the caller last saw. If it no longer matches, nothing is written and the call fails with Aborted (CONFLICT): another manager changed it in the meantime. |






<a name="buygo-v1-CancelRegistrationRequest"></a>

### CancelRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |






<a name="buygo-v1-CancelRegistrationResponse"></a>

### CancelRegistrationResponse







<a name="buygo-v1-ConfirmRegistrationPaymentRequest"></a>

### ConfirmRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| expected_amount | [int64](#int64) |  | The amount the manager saw. Rejected if the record&#39;s amount no longer matches. |






<a name="buygo-v1-ConfirmRegistrationPaymentResponse"></a>

### ConfirmRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-CreateEventManagerInviteRequest"></a>

### CreateEventManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-CreateEventManagerInviteResponse"></a>

### CreateEventManagerInviteResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| invite | [ManagerInvite](#buygo-v1-ManagerInvite) |  |  |
| token | [string](#string) |  |  |






<a name="buygo-v1-CreateEventRequest"></a>

### CreateEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| settings | [EventSettings](#buygo-v1-EventSettings) |  |  |
| items | [EventItemInput](#buygo-v1-EventItemInput) | repeated |  |
| discounts | [EventDiscount](#buygo-v1-EventDiscount) | repeated |  |






<a name="buygo-v1-CreateEventResponse"></a>

### CreateEventResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |
| items | [EventItem](#buygo-v1-EventItem) | repeated |  |
| discounts | [EventDiscount](#buygo-v1-EventDiscount) | repeated |  |






<a name="buygo-v1-DeleteEventRequest"></a>

### DeleteEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-DeleteEventResponse"></a>

### DeleteEventResponse







<a name="buygo-v1-DeleteMyRegistrationPaymentRequest"></a>

### DeleteMyRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteMyRegistrationPaymentResponse"></a>

### DeleteMyRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-Event"></a>

### Event



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| settings | [EventSettings](#buygo-v1-EventSettings) |  |  |
| status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  |  |
| effective_status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  | Status after applying the registration deadline. Clients should use this one. |
| creator | [UserRef](#buygo-v1-UserRef) |  |  |
| cover_image_url | [string](#string) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| can_manage | [bool](#bool) |  |  |
| is_creator | [bool](#bool) |  |  |
| item_count | [int32](#int32) |  |  |
| managers | [UserRef](#buygo-v1-UserRef) | repeated | The next three are returned only when can_manage is true. |
| invites | [ManagerInvite](#buygo-v1-ManagerInvite) | repeated |  |
| registration_count | [int32](#int32) |  |  |
| pending_payment_count | [int32](#int32) |  | Pending payment records of this event, for the payments-tab badge. Only when can_manage. |
| mail_enabled | [bool](#bool) |  | Only for the creator and managers: whether the site sends mail, and when the unpaid reminder last told somebody. |
| unpaid_reminded_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| discord_enabled | [bool](#bool) |  | Only for the creator and managers: whether the site posts to Discord channels, whether this event names one, and whether posting to it failed. No list carries these three; GetEvent and the writes do. |
| discord_webhook_set | [bool](#bool) |  |  |
| discord_webhook_failed | [bool](#bool) |  |  |






<a name="buygo-v1-EventDiscount"></a>

### EventDiscount
Registering for at least min_distinct_items different items takes discount_amount off.
With several rules the largest applicable discount wins.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| min_distinct_items | [int32](#int32) |  |  |
| discount_amount | [int64](#int64) |  |  |






<a name="buygo-v1-EventItem"></a>

### EventItem



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| price | [int64](#int64) |  |  |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| min_participants | [int32](#int32) | optional |  |
| max_participants | [int32](#int32) | optional |  |
| allow_multiple | [bool](#bool) |  |  |
| sort_order | [int32](#int32) |  |  |
| registered_quantity | [int32](#int32) |  | Seats taken across all registrations. |
| remaining | [int32](#int32) | optional | max_participants - registered_quantity. Unset when unlimited. |
| below_minimum | [bool](#bool) |  | True when min_participants is set and not yet reached. |






<a name="buygo-v1-EventItemInput"></a>

### EventItemInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Empty for a new item. |
| name | [string](#string) |  |  |
| price | [int64](#int64) |  |  |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| min_participants | [int32](#int32) | optional | Informational minimum. Unset means none. |
| max_participants | [int32](#int32) | optional | Hard capacity in seats. Unset means unlimited. |
| allow_multiple | [bool](#bool) |  | When false each member may take at most one seat. |






<a name="buygo-v1-EventSettings"></a>

### EventSettings



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| description | [string](#string) |  |  |
| cover_image_key | [string](#string) |  |  |
| start_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| end_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| location | [string](#string) |  |  |
| registration_deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset means no deadline. |
| allow_modification | [bool](#bool) |  | Whether registrants may change their own registration while the event is open. |
| notice_text | [string](#string) |  |  |
| payment | [PaymentSettings](#buygo-v1-PaymentSettings) |  |  |
| organizer_contacts | [OrganizerContacts](#buygo-v1-OrganizerContacts) |  | Unset means none (EV-05). |
| time_zone | [string](#string) |  | IANA name of the time zone where the event takes place, for example &#34;Asia/Taipei&#34;. The start and end times of the event and its items are shown in it. Empty on create means the default time zone (GetMeResponse.default_time_zone); empty on update is rejected (EV-06). |
| visibility | [ItemVisibility](#buygo-v1-ItemVisibility) |  | Who can see this event (EV-07). Unspecified is saved as EVERYONE. |






<a name="buygo-v1-GetEventRequest"></a>

### GetEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-GetEventResponse"></a>

### GetEventResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |
| items | [EventItem](#buygo-v1-EventItem) | repeated |  |
| discounts | [EventDiscount](#buygo-v1-EventDiscount) | repeated |  |






<a name="buygo-v1-GetMyEventRegistrationRequest"></a>

### GetMyEventRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |






<a name="buygo-v1-GetMyEventRegistrationResponse"></a>

### GetMyEventRegistrationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-GetMyRegistrationsRequest"></a>

### GetMyRegistrationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-GetMyRegistrationsResponse"></a>

### GetMyRegistrationsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registrations | [Registration](#buygo-v1-Registration) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-GetRegistrationByCheckinCodeRequest"></a>

### GetRegistrationByCheckinCodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  |  |






<a name="buygo-v1-GetRegistrationByCheckinCodeResponse"></a>

### GetRegistrationByCheckinCodeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-ItemAttendance"></a>

### ItemAttendance



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_item_id | [string](#string) |  |  |
| item_name | [string](#string) |  |  |
| registration_count | [int32](#int32) |  | Registrations that include this item. |
| registered_quantity | [int32](#int32) |  | Seats registered for this item across the whole event. |
| attended_quantity | [int32](#int32) |  | Seats of this item that have arrived across the whole event. |






<a name="buygo-v1-ListAllEventsRequest"></a>

### ListAllEventsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| query | [string](#string) |  |  |






<a name="buygo-v1-ListAllEventsResponse"></a>

### ListAllEventsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| events | [Event](#buygo-v1-Event) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListEventRegistrationsRequest"></a>

### ListEventRegistrationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |
| event_item_id | [string](#string) |  | Only registrations that include this item. Empty means all. |
| not_fully_paid_only | [bool](#bool) |  | Only registrations whose payment status is unpaid or partial. |
| query | [string](#string) |  | Case-insensitive substring match on display name, contact handle, or the account_last5 of any of the registration&#39;s payment records, whatever their status (PY-16). |
| not_fully_attended_only | [bool](#bool) |  | Only registrations with at least one item whose attended_quantity is below its quantity. With event_item_id set, only that item is looked at. |
| payment_pending_only | [bool](#bool) |  | Only registrations with at least one pending payment record (payments page). |
| overpaid_only | [bool](#bool) |  | Only registrations whose payment status is overpaid (shown as 應退). |






<a name="buygo-v1-ListEventRegistrationsResponse"></a>

### ListEventRegistrationsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registrations | [Registration](#buygo-v1-Registration) | repeated | Oldest created first, ties by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |
| attendance | [ItemAttendance](#buygo-v1-ItemAttendance) | repeated | One row per event item, for the whole event regardless of filters and paging. |
| total_count | [int32](#int32) |  | Counts for the filter buttons, for the whole event regardless of filters and paging. |
| not_fully_paid_count | [int32](#int32) |  |  |
| not_fully_attended_count | [int32](#int32) |  |  |
| payment_pending_count | [int32](#int32) |  |  |
| overpaid_count | [int32](#int32) |  |  |
| payment_totals | [PaymentTotals](#buygo-v1-PaymentTotals) |  | Money totals for the whole event, ignoring filters, query and paging (PY-15). |






<a name="buygo-v1-ListEventsRequest"></a>

### ListEventsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListEventsResponse"></a>

### ListEventsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| events | [Event](#buygo-v1-Event) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListManagerEventsRequest"></a>

### ListManagerEventsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| include_archived | [bool](#bool) |  |  |






<a name="buygo-v1-ListManagerEventsResponse"></a>

### ListManagerEventsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| events | [ManagerEvent](#buygo-v1-ManagerEvent) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ManagerEvent"></a>

### ManagerEvent



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |
| registration_count | [int32](#int32) |  |  |
| pending_payment_count | [int32](#int32) |  |  |
| items_below_minimum | [string](#string) | repeated | Names of items that are below their minimum. |






<a name="buygo-v1-Registration"></a>

### Registration



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| event_id | [string](#string) |  |  |
| event_title | [string](#string) |  |  |
| user | [UserRef](#buygo-v1-UserRef) |  |  |
| contact | [Contact](#buygo-v1-Contact) |  |  |
| items | [RegistrationItem](#buygo-v1-RegistrationItem) | repeated |  |
| subtotal | [int64](#int64) |  |  |
| discount | [int64](#int64) |  | Multi-item discount, computed with the rules in force when this registration was last saved and stored with it. |
| payments | [Payment](#buygo-v1-Payment) | repeated |  |
| summary | [PaymentSummary](#buygo-v1-PaymentSummary) |  |  |
| notice_agreed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| can_modify | [bool](#bool) |  | Hints for the member screen. Exact conditions: algorithms A-18. The event is effectively open and allows registrants to modify. |
| can_cancel | [bool](#bool) |  | can_modify, no payment record is confirmed and no seat has arrived. |
| checkin_code | [string](#string) |  | Check-in code for the QR the registrant shows at the door. Filled only by the RPCs that only the registrant can call (SaveMyRegistration, GetMyEventRegistration, GetMyRegistrations and the three ...MyRegistrationPayment RPCs); empty in every manager-side response, even when the caller is the registrant. |
| event_status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  | The event&#39;s status after applying the registration deadline, archived included, so a list of registrations needs no second lookup. |
| event_registration_deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The event&#39;s registration deadline. Unset means none. |
| event_cover_image_url | [string](#string) |  | The address of the event&#39;s cover picture, so a list of registrations needs no second lookup. Empty when the event has none. |
| walk_in | [bool](#bool) |  | True for a walk-in (rule RG-21): there is no user, and contact carries only the note. |
| walk_in_name | [string](#string) |  | The walk-in&#39;s typed name. Empty for a member&#39;s registration, and for a walk-in&#39;s once the name has been cleared, 90 days after the event was archived (rule EV-04). |






<a name="buygo-v1-RegistrationItem"></a>

### RegistrationItem



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_item_id | [string](#string) |  |  |
| item_name | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |
| unit_price | [int64](#int64) |  | Price pinned when the item was first added. |
| attended_quantity | [int32](#int32) |  | Seats that have arrived, 0 to quantity. Set by managers only. |
| attended_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When attendance was last recorded. Unset if never. |
| attended_by | [UserRef](#buygo-v1-UserRef) |  | Who last recorded it. Filled only in manager-side responses. |






<a name="buygo-v1-RegistrationItemInput"></a>

### RegistrationItemInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_item_id | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |






<a name="buygo-v1-RejectRegistrationPaymentRequest"></a>

### RejectRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| reason | [string](#string) |  |  |






<a name="buygo-v1-RejectRegistrationPaymentResponse"></a>

### RejectRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-RemindUnpaidEventRequest"></a>

### RemindUnpaidEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |






<a name="buygo-v1-RemindUnpaidEventResponse"></a>

### RemindUnpaidEventResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| recipient_count | [int32](#int32) |  | How many people a letter was recorded for. |






<a name="buygo-v1-RemoveEventManagerRequest"></a>

### RemoveEventManagerRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveEventManagerResponse"></a>

### RemoveEventManagerResponse







<a name="buygo-v1-RemoveRegistrationRequest"></a>

### RemoveRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveRegistrationResponse"></a>

### RemoveRegistrationResponse







<a name="buygo-v1-RevokeEventManagerInviteRequest"></a>

### RevokeEventManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| invite_id | [string](#string) |  |  |






<a name="buygo-v1-RevokeEventManagerInviteResponse"></a>

### RevokeEventManagerInviteResponse







<a name="buygo-v1-SaveMyRegistrationRequest"></a>

### SaveMyRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event_id | [string](#string) |  |  |
| items | [RegistrationItemInput](#buygo-v1-RegistrationItemInput) | repeated | The complete list. An empty list cancels an existing registration; on a first registration it is rejected. |
| contact | [Contact](#buygo-v1-Contact) |  |  |
| notice_agreed | [bool](#bool) |  | Required while the event has a notice and this registration has no agreement time yet. |






<a name="buygo-v1-SaveMyRegistrationResponse"></a>

### SaveMyRegistrationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  | Unset when the registration was cancelled. |
| cancelled | [bool](#bool) |  |  |






<a name="buygo-v1-SendEventDiscordTestRequest"></a>

### SendEventDiscordTestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-SendEventDiscordTestResponse"></a>

### SendEventDiscordTestResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |






<a name="buygo-v1-SetAttendanceRequest"></a>

### SetAttendanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |
| entries | [AttendanceInput](#buygo-v1-AttendanceInput) | repeated | At least one. An item the registration does not include is NotFound. |






<a name="buygo-v1-SetAttendanceResponse"></a>

### SetAttendanceResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-SetEventDiscordWebhookRequest"></a>

### SetEventDiscordWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| webhook_url | [string](#string) |  | A https://discord.com/api/webhooks/... address; empty clears it. |






<a name="buygo-v1-SetEventDiscordWebhookResponse"></a>

### SetEventDiscordWebhookResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |






<a name="buygo-v1-TransferEventRequest"></a>

### TransferEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| new_creator_user_id | [string](#string) |  |  |






<a name="buygo-v1-TransferEventResponse"></a>

### TransferEventResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |






<a name="buygo-v1-UpdateEventRequest"></a>

### UpdateEventRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| settings | [EventSettings](#buygo-v1-EventSettings) |  | Replaces all settings. |
| items | [EventItemInput](#buygo-v1-EventItemInput) | repeated | The complete list of items, in display order. |
| discounts | [EventDiscount](#buygo-v1-EventDiscount) | repeated | The complete list of discount rules. |






<a name="buygo-v1-UpdateEventResponse"></a>

### UpdateEventResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |
| items | [EventItem](#buygo-v1-EventItem) | repeated |  |
| discounts | [EventDiscount](#buygo-v1-EventDiscount) | repeated |  |






<a name="buygo-v1-UpdateEventStatusRequest"></a>

### UpdateEventStatusRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  |  |
| new_deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| clear_deadline | [bool](#bool) |  |  |






<a name="buygo-v1-UpdateEventStatusResponse"></a>

### UpdateEventStatusResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| event | [Event](#buygo-v1-Event) |  |  |






<a name="buygo-v1-UpdateMyRegistrationPaymentRequest"></a>

### UpdateMyRegistrationPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-UpdateMyRegistrationPaymentResponse"></a>

### UpdateMyRegistrationPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |






<a name="buygo-v1-UpdateWalkInRegistrationRequest"></a>

### UpdateWalkInRegistrationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration_id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| items | [RegistrationItemInput](#buygo-v1-RegistrationItemInput) | repeated | The complete list: items not listed are dropped. At least one. |
| note | [string](#string) |  |  |






<a name="buygo-v1-UpdateWalkInRegistrationResponse"></a>

### UpdateWalkInRegistrationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| registration | [Registration](#buygo-v1-Registration) |  |  |





 

 

 


<a name="buygo-v1-EventService"></a>

### EventService
EventService manages events, their items, discounts, managers, registrations, their payments and attendance.
Lifecycle, visibility, managers, invites and payments follow the same rules as group buys.

--- Event ---

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateEvent | [CreateEventRequest](#buygo-v1-CreateEventRequest) | [CreateEventResponse](#buygo-v1-CreateEventResponse) | CreateEvent creates a draft event. Access: Authenticated (organizer or sysadmin) |
| GetEvent | [GetEventRequest](#buygo-v1-GetEventRequest) | [GetEventResponse](#buygo-v1-GetEventResponse) | GetEvent returns one event with its items and discounts. Drafts are returned only to the creator, managers and sysadmins; archived ones also to members registered for it (rule GB-06). The transfer instructions are blanked for callers who neither manage the event nor have a registration (rule GB-19). One whose visibility is SIGNED_IN (EV-07) answers a guest UNAUTHENTICATED and returns nothing of it, but only when it is open or closed; a draft or archived one stays NOT_FOUND for a guest. Access: Public |
| ListEvents | [ListEventsRequest](#buygo-v1-ListEventsRequest) | [ListEventsResponse](#buygo-v1-ListEventsResponse) | ListEvents lists open and closed events for everyone, leaving out those whose visibility is SIGNED_IN (EV-07). Access: Public |
| ListManagerEvents | [ListManagerEventsRequest](#buygo-v1-ListManagerEventsRequest) | [ListManagerEventsResponse](#buygo-v1-ListManagerEventsResponse) | ListManagerEvents lists events the caller created or manages. Access: Authenticated |
| ListAllEvents | [ListAllEventsRequest](#buygo-v1-ListAllEventsRequest) | [ListAllEventsResponse](#buygo-v1-ListAllEventsResponse) | ListAllEvents lists every event including drafts and archived ones. Access: Admin only |
| UpdateEvent | [UpdateEventRequest](#buygo-v1-UpdateEventRequest) | [UpdateEventResponse](#buygo-v1-UpdateEventResponse) | UpdateEvent changes settings, items and discounts. Items are matched by id: with id = update, without id = add, missing = delete (refused if anyone registered for it). An id that is not an item of this event is rejected. Changing discounts does not change registrations that are already saved. Access: Authenticated (creator or manager) |
| SetEventDiscordWebhook | [SetEventDiscordWebhookRequest](#buygo-v1-SetEventDiscordWebhookRequest) | [SetEventDiscordWebhookResponse](#buygo-v1-SetEventDiscordWebhookResponse) | SetEventDiscordWebhook sets or clears the Discord channel webhook the event posts to. Write-only: no response ever carries the address. Not for access tokens (rule TK-05). Access: Authenticated (creator or manager) |
| SendEventDiscordTest | [SendEventDiscordTestRequest](#buygo-v1-SendEventDiscordTestRequest) | [SendEventDiscordTestResponse](#buygo-v1-SendEventDiscordTestResponse) | SendEventDiscordTest sends one test message to the event&#39;s Discord channel (rule NT-32). The request carries no address: it posts to the stored one. Not for access tokens (rule TK-05). Access: Authenticated (creator or manager) |
| UpdateEventStatus | [UpdateEventStatusRequest](#buygo-v1-UpdateEventStatusRequest) | [UpdateEventStatusResponse](#buygo-v1-UpdateEventStatusResponse) | UpdateEventStatus opens, closes, reopens, archives or restores an event. Access: Authenticated (creator or manager; archive and restore: creator only) |
| DeleteEvent | [DeleteEventRequest](#buygo-v1-DeleteEventRequest) | [DeleteEventResponse](#buygo-v1-DeleteEventResponse) | DeleteEvent deletes an event that has no registrations. Access: Authenticated (creator) |
| TransferEvent | [TransferEventRequest](#buygo-v1-TransferEventRequest) | [TransferEventResponse](#buygo-v1-TransferEventResponse) | TransferEvent makes another user the creator. The old creator becomes a manager. Not for access tokens (rule TK-05). Access: Authenticated (creator) |
| CreateEventManagerInvite | [CreateEventManagerInviteRequest](#buygo-v1-CreateEventManagerInviteRequest) | [CreateEventManagerInviteResponse](#buygo-v1-CreateEventManagerInviteResponse) | CreateEventManagerInvite creates an invite link. The secret is returned only here. Not for access tokens (rule TK-05). Accepting it uses UserService.AcceptManagerInvite. Access: Authenticated (creator) |
| RevokeEventManagerInvite | [RevokeEventManagerInviteRequest](#buygo-v1-RevokeEventManagerInviteRequest) | [RevokeEventManagerInviteResponse](#buygo-v1-RevokeEventManagerInviteResponse) | RevokeEventManagerInvite makes an invite link unusable. The invite must belong to an event. Access: Authenticated (creator) |
| RemoveEventManager | [RemoveEventManagerRequest](#buygo-v1-RemoveEventManagerRequest) | [RemoveEventManagerResponse](#buygo-v1-RemoveEventManagerResponse) | RemoveEventManager removes a manager. A manager may remove themself; favourite-manager lists are not changed. Access: Authenticated (creator; or a manager when user_id is the caller) |
| AddEventManagersFromFavorites | [AddEventManagersFromFavoritesRequest](#buygo-v1-AddEventManagersFromFavoritesRequest) | [AddEventManagersFromFavoritesResponse](#buygo-v1-AddEventManagersFromFavoritesResponse) | AddEventManagersFromFavorites makes users from the caller&#39;s favourite-manager list managers right away, with no invite. Same rules as GroupBuyService.AddManagersFromFavorites, including that an access token may not call it (rule TK-05). Access: Authenticated (creator) |
| SaveMyRegistration | [SaveMyRegistrationRequest](#buygo-v1-SaveMyRegistrationRequest) | [SaveMyRegistrationResponse](#buygo-v1-SaveMyRegistrationResponse) | SaveMyRegistration creates or changes the caller&#39;s single registration for an event. Send the complete list of items wanted; items not listed are dropped. Access: Authenticated |
| GetMyEventRegistration | [GetMyEventRegistrationRequest](#buygo-v1-GetMyEventRegistrationRequest) | [GetMyEventRegistrationResponse](#buygo-v1-GetMyEventRegistrationResponse) | GetMyEventRegistration returns the caller&#39;s registration for one event, if any. Access: Authenticated |
| GetMyRegistrations | [GetMyRegistrationsRequest](#buygo-v1-GetMyRegistrationsRequest) | [GetMyRegistrationsResponse](#buygo-v1-GetMyRegistrationsResponse) | GetMyRegistrations lists the caller&#39;s registrations across events. Access: Authenticated |
| CancelRegistration | [CancelRegistrationRequest](#buygo-v1-CancelRegistrationRequest) | [CancelRegistrationResponse](#buygo-v1-CancelRegistrationResponse) | CancelRegistration removes the caller&#39;s registration. Allowed only while the event is open, modification is allowed and no payment record is confirmed. Access: Authenticated (registrant) Also refused while any seat has arrived (BELOW_ATTENDED). |
| AddMyRegistrationPayment | [AddMyRegistrationPaymentRequest](#buygo-v1-AddMyRegistrationPaymentRequest) | [AddMyRegistrationPaymentResponse](#buygo-v1-AddMyRegistrationPaymentResponse) | AddMyRegistrationPayment reports a payment. It starts as pending. Access: Authenticated (registrant) |
| UpdateMyRegistrationPayment | [UpdateMyRegistrationPaymentRequest](#buygo-v1-UpdateMyRegistrationPaymentRequest) | [UpdateMyRegistrationPaymentResponse](#buygo-v1-UpdateMyRegistrationPaymentResponse) | UpdateMyRegistrationPayment edits one of the caller&#39;s pending payment records. Access: Authenticated (registrant) |
| DeleteMyRegistrationPayment | [DeleteMyRegistrationPaymentRequest](#buygo-v1-DeleteMyRegistrationPaymentRequest) | [DeleteMyRegistrationPaymentResponse](#buygo-v1-DeleteMyRegistrationPaymentResponse) | DeleteMyRegistrationPayment deletes one of the caller&#39;s pending payment records. Access: Authenticated (registrant) |
| ListEventRegistrations | [ListEventRegistrationsRequest](#buygo-v1-ListEventRegistrationsRequest) | [ListEventRegistrationsResponse](#buygo-v1-ListEventRegistrationsResponse) | ListEventRegistrations lists registrations, optionally only those including one item. Access: Authenticated (creator or manager) |
| AdjustRegistration | [AdjustRegistrationRequest](#buygo-v1-AdjustRegistrationRequest) | [AdjustRegistrationResponse](#buygo-v1-AdjustRegistrationResponse) | AdjustRegistration changes a member&#39;s registration on their behalf, at any time until the event is archived (then FailedPrecondition). Still bound by item capacity. Creates the registration if the member has none. Access: Authenticated (creator or manager) |
| AddWalkInRegistration | [AddWalkInRegistrationRequest](#buygo-v1-AddWalkInRegistrationRequest) | [AddWalkInRegistrationResponse](#buygo-v1-AddWalkInRegistrationResponse) | AddWalkInRegistration registers a person at the venue who has no account, by a typed name (rule RG-21), at any time until the event is archived (then FailedPrecondition). One row is one person: the same name twice is two people. Still bound by item capacity. Access: Authenticated (creator or manager) |
| UpdateWalkInRegistration | [UpdateWalkInRegistrationRequest](#buygo-v1-UpdateWalkInRegistrationRequest) | [UpdateWalkInRegistrationResponse](#buygo-v1-UpdateWalkInRegistrationResponse) | UpdateWalkInRegistration replaces a walk-in&#39;s name, items and note (rule RG-22). A member&#39;s registration is refused (FailedPrecondition), and so is an archived event. RemoveRegistration removes a walk-in like any registration. Access: Authenticated (creator or manager of the registration&#39;s event) |
| RemoveRegistration | [RemoveRegistrationRequest](#buygo-v1-RemoveRegistrationRequest) | [RemoveRegistrationResponse](#buygo-v1-RemoveRegistrationResponse) | RemoveRegistration removes a member&#39;s registration, for cancellations the member can no longer do themself. Refused while the confirmed payments do not sum to zero: record the refund first as a negative AddRegistrationPayment. Then refused while any seat has arrived (BELOW_ATTENDED): set attendance back to 0 first. Refused once the event is archived (FailedPrecondition). Access: Authenticated (creator or manager) |
| AddRegistrationPayment | [AddRegistrationPaymentRequest](#buygo-v1-AddRegistrationPaymentRequest) | [AddRegistrationPaymentResponse](#buygo-v1-AddRegistrationPaymentResponse) | AddRegistrationPayment records a payment on the member&#39;s behalf, already confirmed. A negative amount records a refund. Access: Authenticated (creator or manager) |
| ConfirmRegistrationPayment | [ConfirmRegistrationPaymentRequest](#buygo-v1-ConfirmRegistrationPaymentRequest) | [ConfirmRegistrationPaymentResponse](#buygo-v1-ConfirmRegistrationPaymentResponse) | ConfirmRegistrationPayment confirms one payment record. Access: Authenticated (creator or manager) |
| RejectRegistrationPayment | [RejectRegistrationPaymentRequest](#buygo-v1-RejectRegistrationPaymentRequest) | [RejectRegistrationPaymentResponse](#buygo-v1-RejectRegistrationPaymentResponse) | RejectRegistrationPayment rejects one payment record, with an optional reason. Access: Authenticated (creator or manager) |
| SetAttendance | [SetAttendanceRequest](#buygo-v1-SetAttendanceRequest) | [SetAttendanceResponse](#buygo-v1-SetAttendanceResponse) | SetAttendance records how many seats of each listed item have arrived, 0 up to the registered quantity. Items not listed are left as they are. Refused on an archived event. Access: Authenticated (creator or manager) |
| GetRegistrationByCheckinCode | [GetRegistrationByCheckinCodeRequest](#buygo-v1-GetRegistrationByCheckinCodeRequest) | [GetRegistrationByCheckinCodeResponse](#buygo-v1-GetRegistrationByCheckinCodeResponse) | GetRegistrationByCheckinCode finds the registration a scanned check-in code belongs to. An unknown code and a caller who does not manage that event get the same NotFound. Access: Authenticated (creator or manager of the registration&#39;s event) |
| RemindUnpaidEvent | [RemindUnpaidEventRequest](#buygo-v1-RemindUnpaidEventRequest) | [RemindUnpaidEventResponse](#buygo-v1-RemindUnpaidEventResponse) | RemindUnpaidEvent is GroupBuyService.RemindUnpaidGroupBuy for an event&#39;s registrations (walk-ins have nobody to tell). Access: Authenticated (creator or manager) |

 



<a name="buygo_v1_groupbuy-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## buygo/v1/groupbuy.proto



<a name="buygo-v1-AcceptProposalRequest"></a>

### AcceptProposalRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal_id | [string](#string) |  |  |
| expected_version | [int32](#int32) |  | The version the reviewer saw; another one is refused with CONFLICT (PX-09). |
| name | [string](#string) |  | What is accepted, in full: the product and line are made from these, not from the proposal, which keeps what the member typed (PX-11). |
| price_original | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |
| image_key | [string](#string) |  | An uploaded product picture; empty for none. |






<a name="buygo-v1-AcceptProposalResponse"></a>

### AcceptProposalResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal | [Proposal](#buygo-v1-Proposal) |  |  |
| order | [Order](#buygo-v1-Order) |  | The proposer&#39;s order with the new line. |






<a name="buygo-v1-AddCostRequest"></a>

### AddCostRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| cost | [CostInput](#buygo-v1-CostInput) |  |  |






<a name="buygo-v1-AddCostResponse"></a>

### AddCostResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost | [Cost](#buygo-v1-Cost) |  |  |






<a name="buygo-v1-AddGroupBuyVipRequest"></a>

### AddGroupBuyVipRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-AddGroupBuyVipResponse"></a>

### AddGroupBuyVipResponse







<a name="buygo-v1-AddGroupBuyVipsFromFavoritesRequest"></a>

### AddGroupBuyVipsFromFavoritesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_ids | [string](#string) | repeated | 1 to 50 ids. |






<a name="buygo-v1-AddGroupBuyVipsFromFavoritesResponse"></a>

### AddGroupBuyVipsFromFavoritesResponse







<a name="buygo-v1-AddManagersFromFavoritesRequest"></a>

### AddManagersFromFavoritesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_ids | [string](#string) | repeated | 1 to 50 ids. |






<a name="buygo-v1-AddManagersFromFavoritesResponse"></a>

### AddManagersFromFavoritesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| managers | [UserRef](#buygo-v1-UserRef) | repeated | All managers after the change. |






<a name="buygo-v1-AddMyPaymentRequest"></a>

### AddMyPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-AddMyPaymentResponse"></a>

### AddMyPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-AddOrderAdjustmentRequest"></a>

### AddOrderAdjustmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| label | [string](#string) |  |  |
| amount | [int64](#int64) |  |  |






<a name="buygo-v1-AddOrderAdjustmentResponse"></a>

### AddOrderAdjustmentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-AddOrderPaymentRequest"></a>

### AddOrderPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-AddOrderPaymentResponse"></a>

### AddOrderPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-AddProductRequest"></a>

### AddProductRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| product | [ProductInput](#buygo-v1-ProductInput) |  |  |






<a name="buygo-v1-AddProductResponse"></a>

### AddProductResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product | [Product](#buygo-v1-Product) |  |  |






<a name="buygo-v1-AddTrackingNumberRequest"></a>

### AddTrackingNumberRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  | A parcel sent from overseas: at most 20 per group buy. |
| order_id | [string](#string) |  | A parcel sent domestically for this order: at most 5 per order. |
| number | [string](#string) |  |  |
| note | [string](#string) |  |  |






<a name="buygo-v1-AddTrackingNumberResponse"></a>

### AddTrackingNumberResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tracking_numbers | [TrackingNumber](#buygo-v1-TrackingNumber) | repeated | Every tracking number of the same group buy (overseas) or the same order (domestic) after the change, oldest first. |






<a name="buygo-v1-AdjustOrderRequest"></a>

### AdjustOrderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_id | [string](#string) |  | The member whose order is adjusted. |
| items | [DesiredQuantity](#buygo-v1-DesiredQuantity) | repeated | Same meaning as in SaveMyOrder. |
| contact | [Contact](#buygo-v1-Contact) |  | Required only when this creates the order. Unset on an existing order keeps its contact. |






<a name="buygo-v1-AdjustOrderResponse"></a>

### AdjustOrderResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |
| over_limit_spec_ids | [string](#string) | repeated | Specs where the member now exceeds the per-person limit. Informational. |






<a name="buygo-v1-AdvanceBundlesRequest"></a>

### AdvanceBundlesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| from_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | as AdvanceStatusRequest&#39;s |
| to_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  |  |
| bundles | [BundleAdvance](#buygo-v1-BundleAdvance) | repeated | 1 to 100, none twice |






<a name="buygo-v1-AdvanceBundlesResponse"></a>

### AdvanceBundlesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| moved | [Allocation](#buygo-v1-Allocation) | repeated | the lines that moved, each whole |
| fallen | [int32](#int32) |  | pieces that fell to owners in this step |






<a name="buygo-v1-AdvanceStatusRequest"></a>

### AdvanceStatusRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| from_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | One of UNORDERED, ORDERED, ARRIVED_OVERSEAS, SHIPPED_OVERSEAS. |
| to_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | One of ORDERED, ARRIVED_OVERSEAS, SHIPPED_OVERSEAS, ARRIVED_DOMESTIC, and later than from_status. |
| lines | [SpecQuantity](#buygo-v1-SpecQuantity) | repeated |  |






<a name="buygo-v1-AdvanceStatusResponse"></a>

### AdvanceStatusResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| allocations | [Allocation](#buygo-v1-Allocation) | repeated | Only the items that moved (quantity &gt; 0). |






<a name="buygo-v1-Allocation"></a>

### Allocation
One order item&#39;s part of an allocation.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| order_id | [string](#string) |  |  |
| user | [UserRef](#buygo-v1-UserRef) |  |  |
| quantity | [int32](#int32) |  | How many of this item move. 0 in a preview means &#34;not reached yet&#34;. |
| split | [bool](#bool) |  | True when only part of the item moves and the rest stays behind. |
| left_behind | [int32](#int32) |  | item_quantity - quantity. |
| ordered_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When this item was ordered. Allocation goes in this order. |
| item_quantity | [int32](#int32) |  | The item&#39;s quantity before this operation. |






<a name="buygo-v1-BatchAddProductsRequest"></a>

### BatchAddProductsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| products | [ProductInput](#buygo-v1-ProductInput) | repeated |  |
| dry_run | [bool](#bool) |  | Validate and return what would be created, without writing. |






<a name="buygo-v1-BatchAddProductsResponse"></a>

### BatchAddProductsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| products | [Product](#buygo-v1-Product) | repeated | Empty when there are errors. |
| errors | [BatchItemError](#buygo-v1-BatchItemError) | repeated |  |
| written | [bool](#bool) |  |  |






<a name="buygo-v1-BatchItemError"></a>

### BatchItemError



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_index | [int32](#int32) |  | Zero-based index into the request&#39;s products. |
| spec_index | [int32](#int32) |  | Zero-based index into that product&#39;s specs, or -1 when the error is on the product. |
| field | [string](#string) |  | Proto field name without any index, e.g. &#34;price_original&#34; or (with spec_index) &#34;max_quantity&#34;. |
| message | [string](#string) |  |  |






<a name="buygo-v1-Bundle"></a>

### Bundle



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| product_id | [string](#string) |  |  |
| number | [int32](#int32) |  |  |
| owner | [BundlePerson](#buygo-v1-BundlePerson) |  |  |
| pieces | [BundlePiece](#buygo-v1-BundlePiece) | repeated | in the specs&#39; order |
| unclaimed | [int32](#int32) |  | 0 once settled or failed |
| settled_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| ordered_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| failed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| fall_amount | [int64](#int64) | optional | 10, 12 and 13: the owner and managers only |
| self_opened | [bool](#bool) |  |  |
| claimed_amount | [int64](#int64) | optional |  |
| owner_total | [int64](#int64) | optional | always claimed_amount &#43; fall_amount |






<a name="buygo-v1-BundleAdvance"></a>

### BundleAdvance



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |
| spec_ids | [string](#string) | repeated | Empty: every piece. Must be empty when from_status is UNORDERED. |
| seen | [BundleSeen](#buygo-v1-BundleSeen) |  | Required when from_status is UNORDERED, whether the bundle is settled or not (BD-33); otherwise ignored. |






<a name="buygo-v1-BundleCount"></a>

### BundleCount
What everyone sees of an opened bundle. No names: ListBundles has them (BD-44).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| number | [int32](#int32) |  |  |
| pieces | [PieceCount](#buygo-v1-PieceCount) | repeated | in the specs&#39; order |
| settled | [bool](#bool) |  | takes no more claims |
| failed | [bool](#bool) |  |  |






<a name="buygo-v1-BundleInput"></a>

### BundleInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| opening | [BundleOpening](#buygo-v1-BundleOpening) |  |  |
| max_bundles | [int32](#int32) |  | The most bundles that may be open at once, 1 to 100. |






<a name="buygo-v1-BundlePerson"></a>

### BundlePerson



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| display_name | [string](#string) |  |  |
| me | [bool](#bool) |  |  |
| user_id | [string](#string) |  | managers only |
| order_id | [string](#string) |  | managers only |






<a name="buygo-v1-BundlePiece"></a>

### BundlePiece



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| total | [int32](#int32) |  |  |
| unclaimed | [int32](#int32) |  |  |
| shares | [BundleShare](#buygo-v1-BundleShare) | repeated | by ordered_at, then item ID |






<a name="buygo-v1-BundleShare"></a>

### BundleShare



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| person | [BundlePerson](#buygo-v1-BundlePerson) |  |  |
| quantity | [int32](#int32) |  |  |
| fallback | [bool](#bool) |  |  |
| order_item_id | [string](#string) |  | managers only |
| status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | managers only |
| unit_price | [int64](#int64) | optional | managers only; unset under whole-order pricing |
| amount | [int64](#int64) | optional | the line&#39;s; as unit_price |






<a name="buygo-v1-CancelMyBundleRequest"></a>

### CancelMyBundleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |






<a name="buygo-v1-CancelMyBundleResponse"></a>

### CancelMyBundleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  | unset when the order went with it |
| order_cancelled | [bool](#bool) |  |  |






<a name="buygo-v1-CancelOrderRequest"></a>

### CancelOrderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |






<a name="buygo-v1-CancelOrderResponse"></a>

### CancelOrderResponse







<a name="buygo-v1-ChangeBundleOwnerRequest"></a>

### ChangeBundleOwnerRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |
| contact | [Contact](#buygo-v1-Contact) |  | required when they have no order |
| seen | [BundleSeen](#buygo-v1-BundleSeen) |  | Required. fallen and fall_amount are compared only once the bundle is settled. |
| expected_receiver_amount | [int64](#int64) |  | PreviewBundleChange&#39;s receiver_amount; 0 before settling. |
| expected_confirmed_share | [bool](#bool) |  | PreviewBundleChange&#39;s has_confirmed_share; a share confirmed since is a CONFLICT. |






<a name="buygo-v1-ChangeBundleOwnerResponse"></a>

### ChangeBundleOwnerResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle | [Bundle](#buygo-v1-Bundle) |  |  |






<a name="buygo-v1-ConfirmCostShareRequest"></a>

### ConfirmCostShareRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |






<a name="buygo-v1-ConfirmCostShareResponse"></a>

### ConfirmCostShareResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost | [Cost](#buygo-v1-Cost) |  |  |
| shares | [CostShare](#buygo-v1-CostShare) | repeated |  |






<a name="buygo-v1-ConfirmPaymentRequest"></a>

### ConfirmPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| expected_amount | [int64](#int64) |  | The amount the manager saw. Rejected if the record&#39;s amount no longer matches. |






<a name="buygo-v1-ConfirmPaymentResponse"></a>

### ConfirmPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-ConvertProposedProductRequest"></a>

### ConvertProposedProductRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_id | [string](#string) |  |  |






<a name="buygo-v1-ConvertProposedProductResponse"></a>

### ConvertProposedProductResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product | [Product](#buygo-v1-Product) |  |  |






<a name="buygo-v1-Cost"></a>

### Cost



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| kind | [CostKind](#buygo-v1-CostKind) |  |  |
| name | [string](#string) |  |  |
| amount | [string](#string) |  | Decimal string. |
| currency | [string](#string) |  | &#34;TWD&#34; or the group buy&#39;s source currency. |
| shared | [bool](#bool) |  |  |
| split_method | [SplitMethod](#buygo-v1-SplitMethod) |  |  |
| share_confirmed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset until sharing is confirmed. |
| amount_twd | [int64](#int64) |  | Amount converted to TWD. |
| confirmed_shares | [CostShare](#buygo-v1-CostShare) | repeated | Frozen shares, filled only when share_confirmed_at is set. Ordered by member name, then order id. This is where confirmed amounts are read after a reload. |
| confirmed_shares_total | [int64](#int64) |  | Sum of confirmed_shares amounts; 0 when not confirmed. |






<a name="buygo-v1-CostInput"></a>

### CostInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [CostKind](#buygo-v1-CostKind) |  |  |
| name | [string](#string) |  |  |
| amount | [string](#string) |  |  |
| currency | [string](#string) |  |  |
| shared | [bool](#bool) |  |  |
| split_method | [SplitMethod](#buygo-v1-SplitMethod) |  |  |






<a name="buygo-v1-CostShare"></a>

### CostShare



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| user | [UserRef](#buygo-v1-UserRef) |  |  |
| amount | [int64](#int64) |  |  |






<a name="buygo-v1-CreateGroupBuyRequest"></a>

### CreateGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| settings | [GroupBuySettings](#buygo-v1-GroupBuySettings) |  |  |






<a name="buygo-v1-CreateGroupBuyResponse"></a>

### CreateGroupBuyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |






<a name="buygo-v1-CreateManagerInviteRequest"></a>

### CreateManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset means 7 days from now. At most 30 days. |






<a name="buygo-v1-CreateManagerInviteResponse"></a>

### CreateManagerInviteResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| invite | [ManagerInvite](#buygo-v1-ManagerInvite) |  |  |
| token | [string](#string) |  | Secret to put in the link. Shown once. |






<a name="buygo-v1-CreateRateRoundingTemplateRequest"></a>

### CreateRateRoundingTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate) |  |  |






<a name="buygo-v1-CreateRateRoundingTemplateResponse"></a>

### CreateRateRoundingTemplateResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate) |  |  |






<a name="buygo-v1-CreateSpecTemplateRequest"></a>

### CreateSpecTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [SpecTemplate](#buygo-v1-SpecTemplate) |  |  |






<a name="buygo-v1-CreateSpecTemplateResponse"></a>

### CreateSpecTemplateResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [SpecTemplate](#buygo-v1-SpecTemplate) |  |  |






<a name="buygo-v1-DeleteCostRequest"></a>

### DeleteCostRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteCostResponse"></a>

### DeleteCostResponse







<a name="buygo-v1-DeleteGroupBuyRequest"></a>

### DeleteGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-DeleteGroupBuyResponse"></a>

### DeleteGroupBuyResponse







<a name="buygo-v1-DeleteMyPaymentRequest"></a>

### DeleteMyPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteMyPaymentResponse"></a>

### DeleteMyPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-DeleteOrderAdjustmentRequest"></a>

### DeleteOrderAdjustmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| adjustment_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteOrderAdjustmentResponse"></a>

### DeleteOrderAdjustmentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-DeleteProductRequest"></a>

### DeleteProductRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteProductResponse"></a>

### DeleteProductResponse







<a name="buygo-v1-DeleteRateRoundingTemplateRequest"></a>

### DeleteRateRoundingTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-DeleteRateRoundingTemplateResponse"></a>

### DeleteRateRoundingTemplateResponse







<a name="buygo-v1-DeleteSpecTemplateRequest"></a>

### DeleteSpecTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-DeleteSpecTemplateResponse"></a>

### DeleteSpecTemplateResponse







<a name="buygo-v1-DeleteTrackingNumberRequest"></a>

### DeleteTrackingNumberRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tracking_number_id | [string](#string) |  |  |






<a name="buygo-v1-DeleteTrackingNumberResponse"></a>

### DeleteTrackingNumberResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tracking_numbers | [TrackingNumber](#buygo-v1-TrackingNumber) | repeated | As in AddTrackingNumberResponse. |






<a name="buygo-v1-DesiredQuantity"></a>

### DesiredQuantity



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| quantity | [int32](#int32) |  | Total non-failed quantity the member wants for this spec, including items already ordered. |
| bundle_id | [string](#string) |  | Set for a piece of a bundle product, and only then: the opened bundle it is claimed in. quantity is then the member&#39;s claim in that bundle. |






<a name="buygo-v1-FailBundleRequest"></a>

### FailBundleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |
| expected_confirmed_share | [bool](#bool) |  | Set after the manager was told that a cost share is already confirmed and will not change (BD-24); without it such a request is CONFLICT. |






<a name="buygo-v1-FailBundleResponse"></a>

### FailBundleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle | [Bundle](#buygo-v1-Bundle) |  |  |






<a name="buygo-v1-FailOrderItemRequest"></a>

### FailOrderItemRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_item_id | [string](#string) |  |  |
| quantity | [int32](#int32) | optional | Unset fails the whole item. |






<a name="buygo-v1-FailOrderItemResponse"></a>

### FailOrderItemResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-FailSpecItemsRequest"></a>

### FailSpecItemsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| from_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | Any status except DELIVERED and FAILED. |
| lines | [SpecQuantity](#buygo-v1-SpecQuantity) | repeated |  |






<a name="buygo-v1-FailSpecItemsResponse"></a>

### FailSpecItemsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| allocations | [Allocation](#buygo-v1-Allocation) | repeated |  |






<a name="buygo-v1-GetGroupBuyRequest"></a>

### GetGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-GetGroupBuyResponse"></a>

### GetGroupBuyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |
| products | [Product](#buygo-v1-Product) | repeated | The products everyone who can read the group buy sees, for every caller. |
| proposed_products | [Product](#buygo-v1-Product) | repeated | The products members proposed (PX-18): all of them for the people who run the group buy, a member&#39;s own for that member, none for anyone else. Not counted in product_count. |






<a name="buygo-v1-GetMyGroupBuyOrderRequest"></a>

### GetMyGroupBuyOrderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |






<a name="buygo-v1-GetMyGroupBuyOrderResponse"></a>

### GetMyGroupBuyOrderResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  | Unset when the caller has no order here. |






<a name="buygo-v1-GetMyOrdersRequest"></a>

### GetMyOrdersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-GetMyOrdersResponse"></a>

### GetMyOrdersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| orders | [Order](#buygo-v1-Order) | repeated | Orders with something to act on (the conditions of GetMyTodos) first, then newest first. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-GetOrderByPickupCodeRequest"></a>

### GetOrderByPickupCodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [string](#string) |  |  |






<a name="buygo-v1-GetOrderByPickupCodeResponse"></a>

### GetOrderByPickupCodeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| order_id | [string](#string) |  |  |






<a name="buygo-v1-GetOrderRequest"></a>

### GetOrderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |






<a name="buygo-v1-GetOrderResponse"></a>

### GetOrderResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-GetProfitSummaryRequest"></a>

### GetProfitSummaryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |






<a name="buygo-v1-GetProfitSummaryResponse"></a>

### GetProfitSummaryResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| goods_revenue | [int64](#int64) |  |  |
| share_revenue | [int64](#int64) |  |  |
| adjustments | [int64](#int64) |  |  |
| revenue | [int64](#int64) |  |  |
| goods_cost | [int64](#int64) |  |  |
| other_costs | [int64](#int64) |  | Every recorded cost in TWD, shared or not. |
| costs | [Cost](#buygo-v1-Cost) | repeated |  |
| cost | [int64](#int64) |  |  |
| profit | [int64](#int64) |  |  |
| shipping_collected | [int64](#int64) |  | Not part of profit: domestic shipping collected from members. |
| confirmed_payments | [int64](#int64) |  |  |
| rate_used | [string](#string) |  | The rate used for goods_cost, and whether it fell back to the quote rate. |
| used_quote_rate | [bool](#bool) |  |  |
| proxy_fee_revenue | [int64](#int64) |  | The proxy fees, part of revenue (PX-31). |






<a name="buygo-v1-GetSpecSummaryRequest"></a>

### GetSpecSummaryRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |






<a name="buygo-v1-GetSpecSummaryResponse"></a>

### GetSpecSummaryResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rows | [SpecSummaryRow](#buygo-v1-SpecSummaryRow) | repeated | Every spec of the group buy, including specs nobody ordered (empty quantities). |
| buyer_count | [int32](#int32) |  | Orders that have at least one non-failed item. |
| pending_payment_count | [int32](#int32) |  | Payment records waiting for confirmation, for the badge on the payments tab. |
| overseas_tracking_numbers | [TrackingNumber](#buygo-v1-TrackingNumber) | repeated | Tracking numbers of the parcels sent from overseas for this group buy, oldest first. Only this response carries them: members and visitors never receive them (TN-05). |
| pending_proposal_count | [int32](#int32) |  | Proposed products waiting for review, for the badge on the products tab (PX-36). |






<a name="buygo-v1-GroupBuy"></a>

### GroupBuy



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| settings | [GroupBuySettings](#buygo-v1-GroupBuySettings) |  |  |
| status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  | Stored status. |
| effective_status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  | Status after applying the deadline. Clients should use this one. |
| creator | [UserRef](#buygo-v1-UserRef) |  |  |
| cover_image_url | [string](#string) |  |  |
| payment_timing_changed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| can_manage | [bool](#bool) |  | True when the caller may open the management screens of this group buy. |
| is_creator | [bool](#bool) |  | True when the caller is the creator or a sysadmin. |
| product_count | [int32](#int32) |  |  |
| managers | [UserRef](#buygo-v1-UserRef) | repeated | Managers and invites. Returned only when can_manage is true. invites lists every invite that is not revoked and is either unexpired or already used, newest first. |
| invites | [ManagerInvite](#buygo-v1-ManagerInvite) | repeated |  |
| order_count | [int32](#int32) |  | Number of orders. Returned only when can_manage is true. |
| vip_exchange_rate | [string](#string) |  | The quoted rate of VIP members (decimal string, rule VP-01). Empty when there is none, and for callers who neither manage the group buy nor are one of its VIPs (VP-08). |
| viewer_is_vip | [bool](#bool) |  | True when the caller is on the VIP list and a VIP rate is set, so their prices are the VIP ones. Set by GetGroupBuy only. Managers receive the VIP fields without being VIPs. |
| mail_enabled | [bool](#bool) |  | Only for the creator and managers: whether the site sends mail, and when the unpaid reminder last told somebody. |
| unpaid_reminded_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| discord_enabled | [bool](#bool) |  | Only for the creator and managers: whether the site posts to Discord channels, whether this group buy names one, and whether posting to it failed. No list carries these three; GetGroupBuy and the writes do. |
| discord_webhook_set | [bool](#bool) |  |  |
| discord_webhook_failed | [bool](#bool) |  |  |






<a name="buygo-v1-GroupBuySettings"></a>

### GroupBuySettings
Settings a creator or manager can edit. Used by create and update.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| description | [string](#string) |  |  |
| cover_image_key | [string](#string) |  |  |
| deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset means no deadline. |
| source_currency | [string](#string) |  | Three upper-case letters, ISO 4217 style, for example &#34;JPY&#34;. &#34;TWD&#34; is allowed. |
| exchange_rate | [string](#string) |  | Quote rate, decimal string: at most 6 decimal places, greater than 0. Inputs with more places, signs, separators, spaces or exponents are rejected with InvalidArgument, never rounded. |
| actual_exchange_rate | [string](#string) |  | Rate actually paid, decimal string. Empty if unknown. Used for profit only. Returned only to the creator, managers and sysadmins; empty for everyone else. |
| rounding | [Rounding](#buygo-v1-Rounding) |  |  |
| pricing_mode | [PricingMode](#buygo-v1-PricingMode) |  | Cannot change once any order item exists. Same for source_currency. |
| notice_text | [string](#string) |  |  |
| expected_arrival_text | [string](#string) |  |  |
| pickup_timing | [PickupTiming](#buygo-v1-PickupTiming) |  |  |
| payment_timing | [PaymentTiming](#buygo-v1-PaymentTiming) |  |  |
| payment | [PaymentSettings](#buygo-v1-PaymentSettings) |  |  |
| pickup_options | [PickupOption](#buygo-v1-PickupOption) | repeated | The full set of offered pickup options. At most one per type. |
| organizer_contacts | [OrganizerContacts](#buygo-v1-OrganizerContacts) |  | Unset means none (GB-23). |
| visibility | [ItemVisibility](#buygo-v1-ItemVisibility) |  | Who can see this group buy (GB-25). Unspecified is saved as EVERYONE. |
| proxy | [ProxySettings](#buygo-v1-ProxySettings) |  | Unlike every other field here, an update that leaves this unset changes nothing of it; a create that leaves it unset means proposals off, with a limit of 20 (PX-01). Every response carries it, for everyone who can read the group buy. |






<a name="buygo-v1-ListAllGroupBuysRequest"></a>

### ListAllGroupBuysRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| query | [string](#string) |  |  |






<a name="buygo-v1-ListAllGroupBuysResponse"></a>

### ListAllGroupBuysResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buys | [GroupBuy](#buygo-v1-GroupBuy) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListBundlesRequest"></a>

### ListBundlesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| product_id | [string](#string) |  | empty: every bundle product |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListBundlesResponse"></a>

### ListBundlesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundles | [Bundle](#buygo-v1-Bundle) | repeated | by the product&#39;s place, then number |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListCostsRequest"></a>

### ListCostsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListCostsResponse"></a>

### ListCostsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| costs | [Cost](#buygo-v1-Cost) | repeated | Oldest first, then by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListGroupBuyOrdersRequest"></a>

### ListGroupBuyOrdersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |
| filter | [OrderFilter](#buygo-v1-OrderFilter) |  |  |
| query | [string](#string) |  | Case-insensitive substring match on the member&#39;s display name, contact handle, or the account_last5 of any of the order&#39;s payment records, whatever their status (PY-16). |






<a name="buygo-v1-ListGroupBuyOrdersResponse"></a>

### ListGroupBuyOrdersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| orders | [Order](#buygo-v1-Order) | repeated | Oldest created first, ties by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |
| filter_counts | [ListGroupBuyOrdersResponse.FilterCountsEntry](#buygo-v1-ListGroupBuyOrdersResponse-FilterCountsEntry) | repeated | Row counts per filter for the filter chips, keyed by OrderFilter number; key 0 is &#34;all&#34;. Every filter has a key. Counts cover the whole group buy, ignoring query and paging. |
| payment_totals | [PaymentTotals](#buygo-v1-PaymentTotals) |  | Money totals for the whole group buy, ignoring filter, query and paging (PY-15). |






<a name="buygo-v1-ListGroupBuyOrdersResponse-FilterCountsEntry"></a>

### ListGroupBuyOrdersResponse.FilterCountsEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [int32](#int32) |  |  |
| value | [int32](#int32) |  |  |






<a name="buygo-v1-ListGroupBuyVipsRequest"></a>

### ListGroupBuyVipsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListGroupBuyVipsResponse"></a>

### ListGroupBuyVipsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [UserRef](#buygo-v1-UserRef) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |
| deleted_user_ids | [string](#string) | repeated | Those of this page&#39;s users who deleted their account. They stay because they have an order here, and cannot be removed (VP-07). |






<a name="buygo-v1-ListGroupBuysRequest"></a>

### ListGroupBuysRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListGroupBuysResponse"></a>

### ListGroupBuysResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buys | [GroupBuy](#buygo-v1-GroupBuy) | repeated | Open ones first: those with a deadline by nearest deadline, then those without by newest created. Then closed ones: by most recent deadline, those without a deadline last by newest created. Ties by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListManagerGroupBuysRequest"></a>

### ListManagerGroupBuysRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| include_archived | [bool](#bool) |  |  |






<a name="buygo-v1-ListManagerGroupBuysResponse"></a>

### ListManagerGroupBuysResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buys | [ManagerGroupBuy](#buygo-v1-ManagerGroupBuy) | repeated | Newest created first, ties by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListMyProposalsRequest"></a>

### ListMyProposalsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListMyProposalsResponse"></a>

### ListMyProposalsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposals | [Proposal](#buygo-v1-Proposal) | repeated | Newest first; one member has at most 100 (PX-06). |
| has_contact | [bool](#bool) |  | Proposing again needs no contact. |
| notice_agreed | [bool](#bool) |  | Proposing again needs no agreement to the notice. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListPastBundlesRequest"></a>

### ListPastBundlesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Empty: all. Otherwise only the products of this name, both compared trimmed. |
| exclude_group_buy_id | [string](#string) |  |  |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListPastBundlesResponse"></a>

### ListPastBundlesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundles | [PastBundle](#buygo-v1-PastBundle) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListProposalsRequest"></a>

### ListProposalsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| status | [ProposalStatus](#buygo-v1-ProposalStatus) |  | UNSPECIFIED: all of them. |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListProposalsResponse"></a>

### ListProposalsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposals | [Proposal](#buygo-v1-Proposal) | repeated | The waiting ones first, oldest first; then by when decided, newest first. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |
| pending_count | [int32](#int32) |  | All that wait for review, whatever the filter. |






<a name="buygo-v1-ListRateRoundingTemplatesRequest"></a>

### ListRateRoundingTemplatesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListRateRoundingTemplatesResponse"></a>

### ListRateRoundingTemplatesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| templates | [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate) | repeated | Oldest first, then by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListSpecTemplatesRequest"></a>

### ListSpecTemplatesRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListSpecTemplatesResponse"></a>

### ListSpecTemplatesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| templates | [SpecTemplate](#buygo-v1-SpecTemplate) | repeated | Oldest first, then by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ManagerGroupBuy"></a>

### ManagerGroupBuy



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |
| order_count | [int32](#int32) |  |  |
| item_quantity | [int32](#int32) |  | Sum of quantities of non-failed order items. |
| pending_payment_count | [int32](#int32) |  | Payment records waiting for confirmation. |
| deliverable_order_count | [int32](#int32) |  | Orders that have at least one item arrived domestically and not yet delivered. |
| pending_proposal_count | [int32](#int32) |  | Proposed products waiting for review (PX-36). |






<a name="buygo-v1-MarkOrderDeliveredRequest"></a>

### MarkOrderDeliveredRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| order_item_ids | [string](#string) | repeated | Empty means every item of this order in ARRIVED_DOMESTIC. Listed items must be ORDERED or later and not delivered or failed. |






<a name="buygo-v1-MarkOrderDeliveredResponse"></a>

### MarkOrderDeliveredResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-MoveBundleItemRequest"></a>

### MoveBundleItemRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_item_id | [string](#string) |  |  |
| quantity | [int32](#int32) |  | 1 to the line&#39;s |
| to_user_id | [string](#string) |  | required; the screen fills in the owner |
| contact | [Contact](#buygo-v1-Contact) |  | required when they have no order |
| expected_from_user_id | [string](#string) |  | What the manager saw; anything else now is a CONFLICT (BD-39). |
| expected_owner_user_id | [string](#string) |  |  |
| expected_line_quantity | [int32](#int32) |  |  |
| expected_receiver_amount | [int64](#int64) |  | PreviewBundleChange&#39;s receiver_amount and giver_amount. |
| expected_giver_amount | [int64](#int64) |  |  |
| expected_confirmed_share | [bool](#bool) |  | PreviewBundleChange&#39;s has_confirmed_share; a share confirmed since is a CONFLICT. |






<a name="buygo-v1-MoveBundleItemResponse"></a>

### MoveBundleItemResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle | [Bundle](#buygo-v1-Bundle) |  |  |






<a name="buygo-v1-NewBundle"></a>

### NewBundle
A bundle a member opens and becomes the owner of.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | A new UUID chosen by the client: the same request sent twice opens one bundle. |
| product_id | [string](#string) |  |  |
| pieces | [DesiredQuantity](#buygo-v1-DesiredQuantity) | repeated | The pieces claimed in it; their bundle_id is left empty. |






<a name="buygo-v1-OpenBundleRequest"></a>

### OpenBundleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | made by the client, as in NewBundle |
| product_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |
| contact | [Contact](#buygo-v1-Contact) |  | required when they have no order |






<a name="buygo-v1-OpenBundleResponse"></a>

### OpenBundleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle | [Bundle](#buygo-v1-Bundle) |  |  |






<a name="buygo-v1-Order"></a>

### Order



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| group_buy_id | [string](#string) |  |  |
| group_buy_title | [string](#string) |  |  |
| user | [UserRef](#buygo-v1-UserRef) |  |  |
| contact | [Contact](#buygo-v1-Contact) |  |  |
| pickup | [Pickup](#buygo-v1-Pickup) |  | Unset until the member chooses. |
| shipping_fee | [int64](#int64) |  |  |
| pickup_external_url | [string](#string) |  | The convenience-store link that applies to this order: the individual one if set, otherwise the group-wide one. Empty when none is available yet. |
| pickup_external_done_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| items | [OrderItem](#buygo-v1-OrderItem) | repeated |  |
| adjustments | [OrderAdjustment](#buygo-v1-OrderAdjustment) | repeated |  |
| cost_shares | [OrderCostShare](#buygo-v1-OrderCostShare) | repeated |  |
| payments | [Payment](#buygo-v1-Payment) | repeated |  |
| goods_amount | [int64](#int64) |  | Goods subtotal over non-failed items. |
| summary | [PaymentSummary](#buygo-v1-PaymentSummary) |  |  |
| notice_agreed_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| can_edit_items | [bool](#bool) |  | Hints for the member screen, computed by the server. Exact conditions: algorithms A-18. The group buy is effectively open, so the member can still change quantities. |
| can_cancel | [bool](#bool) |  | All conditions of CancelOrder hold right now. |
| needs_pickup_choice | [bool](#bool) |  | No pickup chosen yet and it is time to choose (timing AT_ORDER, or an item arrived domestically). |
| payment_timing | [PaymentTiming](#buygo-v1-PaymentTiming) |  |  |
| payment_timing_changed | [bool](#bool) |  | The organizer changed the payment timing after this order was created. |
| pickup_note | [string](#string) |  | Current note of the chosen pickup option (PK-08). Empty when none is chosen or no note. |
| group_buy_status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  | The group buy&#39;s status after applying the deadline, archived included, so a list of orders needs no second lookup. |
| group_buy_deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | The group buy&#39;s deadline. Unset means none. |
| group_buy_cover_image_url | [string](#string) |  | The address of the group buy&#39;s cover picture, so a list of orders needs no second lookup. Empty when the group buy has none. |
| tracking_numbers | [TrackingNumber](#buygo-v1-TrackingNumber) | repeated | Tracking numbers of the parcels sent domestically for this order, oldest first (TN-05: the order&#39;s owner and the people who run the group buy read them). Removed with the recipient data 90 days after the group buy was archived (TN-07). |
| pickup_code | [string](#string) |  | The code behind the order&#39;s pickup QR. Only to the order&#39;s owner, in the responses of the RPCs only they can call; empty in every manager response (QR-03). |
| proxy_fee | [int64](#int64) |  | The fee on proposed products over non-failed items (PX-28). Not part of goods_amount. |
| bundles | [OwnedBundle](#buygo-v1-OwnedBundle) | repeated | The bundles this member owns in the group buy, failed ones left out, by product then number. |
| bundles_fall_total | [int64](#int64) |  | What the unclaimed pieces of the unsettled bundles would add to the goods if nobody else claimed one, as claims stand now. |






<a name="buygo-v1-OrderAdjustment"></a>

### OrderAdjustment



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| label | [string](#string) |  |  |
| amount | [int64](#int64) |  | Positive adds to what the member owes, negative reduces it. Never zero. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-OrderCostShare"></a>

### OrderCostShare



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |
| cost_name | [string](#string) |  |  |
| amount | [int64](#int64) |  |  |






<a name="buygo-v1-OrderItem"></a>

### OrderItem



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| product_id | [string](#string) |  |  |
| spec_id | [string](#string) |  |  |
| product_name | [string](#string) |  |  |
| spec_name | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |
| unit_price | [int64](#int64) | optional | Pinned unit price. Unset under whole-order pricing. |
| status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  |  |
| ordered_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| member_proposed | [bool](#bool) |  | The line is of a proposed product: its member cannot raise it (PX-16). |
| unit_proxy_fee | [int64](#int64) | optional | Pinned fee of one unit (PX-25); 0 on a line without a fee. Unset under whole-order pricing, like unit_price. |
| bundle_id | [string](#string) |  | A piece of a bundle product: the opened bundle it is in, and that bundle&#39;s number. Empty and 0 on an ordinary line. |
| bundle_number | [int32](#int32) |  |  |
| bundle_fallback | [bool](#bool) |  | Nobody claimed it and it fell to the bundle&#39;s owner. |






<a name="buygo-v1-OwnedBundle"></a>

### OwnedBundle
A bundle the order&#39;s member owns, and what it comes to (amounts in TWD).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| bundle_id | [string](#string) |  |  |
| product_id | [string](#string) |  |  |
| product_name | [string](#string) |  |  |
| number | [int32](#int32) |  |  |
| self_opened | [bool](#bool) |  | The owner opened it and keeps at least one piece. |
| settled | [bool](#bool) |  |  |
| ordered | [bool](#bool) |  |  |
| unclaimed | [int32](#int32) |  | Pieces nobody holds; 0 once settled. |
| fall_amount | [int64](#int64) |  | What falls to the owner, or fell once settled. |
| can_cancel | [bool](#bool) |  | CancelMyBundle would go through. |
| others_claimed | [bool](#bool) |  |  |
| claimed_amount | [int64](#int64) |  | What the owner&#39;s own claims in it come to. |
| owner_total | [int64](#int64) |  | Always claimed_amount &#43; fall_amount. |






<a name="buygo-v1-PastBundle"></a>

### PastBundle



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_id | [string](#string) |  |  |
| group_buy_title | [string](#string) |  |  |
| name | [string](#string) |  |  |
| source_currency | [string](#string) |  |  |
| price_original | [string](#string) |  | Decimal string in source_currency, like the pieces&#39;. |
| pieces | [PastPiece](#buygo-v1-PastPiece) | repeated |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When the group buy was created. |






<a name="buygo-v1-PastPiece"></a>

### PastPiece



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| bundle_quantity | [int32](#int32) |  |  |
| price_original | [string](#string) |  |  |






<a name="buygo-v1-Pickup"></a>

### Pickup
In store pickup with EXTERNAL_LINK mode the four recipient fields are not collected: values
sent are cleared without error and nothing is required (PK-05).
The recipient and the address are cleared 90 days after the group buy was archived (GB-22):
HOME, or STORE with a store_name, then comes without a recipient_name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PickupType](#buygo-v1-PickupType) |  |  |
| recipient_name | [string](#string) |  |  |
| recipient_phone | [string](#string) |  |  |
| address | [string](#string) |  | Home delivery. |
| store_brand | [string](#string) |  | Store pickup in COLLECT mode. |
| store_name | [string](#string) |  |  |






<a name="buygo-v1-PickupOption"></a>

### PickupOption



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [PickupType](#buygo-v1-PickupType) |  |  |
| fee | [int64](#int64) |  | Domestic shipping fee the member pays for this option. |
| info_mode | [PickupInfoMode](#buygo-v1-PickupInfoMode) |  |  |
| external_url | [string](#string) |  | Shared link for EXTERNAL_LINK mode. May be empty until shortly before shipping. Returned only to the creator, managers, sysadmins and callers who have an order in this group buy; empty for everyone else and in list responses. |
| note | [string](#string) |  | Optional organizer note shown wherever members choose a pickup method and on their order, e.g. &#34;面交（限雙北）&#34;. Plain text, at most 30 characters; empty means none. Public, like fee. |






<a name="buygo-v1-PieceCount"></a>

### PieceCount



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| claimed | [int32](#int32) |  |  |






<a name="buygo-v1-PreviewAdvanceRequest"></a>

### PreviewAdvanceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| from_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  |  |
| to_status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  | A later status as in AdvanceStatus, or FAILED to preview FailSpecItems (latest order first). |
| lines | [SpecQuantity](#buygo-v1-SpecQuantity) | repeated |  |






<a name="buygo-v1-PreviewAdvanceResponse"></a>

### PreviewAdvanceResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| allocations | [Allocation](#buygo-v1-Allocation) | repeated | One row for every item of the listed specs that is in from_status, in allocation order, including the ones that would get nothing (quantity 0). |






<a name="buygo-v1-PreviewBundleChangeRequest"></a>

### PreviewBundleChangeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| open_product_id | [string](#string) |  | appoint user_id as a new bundle&#39;s owner |
| change_bundle_id | [string](#string) |  | make user_id its owner |
| move_order_item_id | [string](#string) |  | move quantity of the line to user_id |
| quantity | [int32](#int32) |  | for a move |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-PreviewBundleChangeResponse"></a>

### PreviewBundleChangeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| seen | [BundleSeen](#buygo-v1-BundleSeen) |  | the bundle now; unset for a new one |
| receiver_amount | [int64](#int64) |  | how much user_id&#39;s goods go up at once |
| giver_amount | [int64](#int64) |  | how much the present holder&#39;s go down |
| worst_case_amount | [int64](#int64) |  | how much user_id&#39;s could go up in all, if everyone else unclaims |
| receiver_has_order | [bool](#bool) |  | false: ask for a contact |
| has_confirmed_share | [bool](#bool) |  | the group buy has a confirmed cost share |
| giver_user_id | [string](#string) |  | for a move |
| line_quantity | [int32](#int32) |  | for a move |






<a name="buygo-v1-PreviewCostShareRequest"></a>

### PreviewCostShareRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |






<a name="buygo-v1-PreviewCostShareResponse"></a>

### PreviewCostShareResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| amount_twd | [int64](#int64) |  |  |
| shares | [CostShare](#buygo-v1-CostShare) | repeated |  |
| shares_total | [int64](#int64) |  | Sum of shares. May differ from amount_twd by a few dollars because each share is rounded. |






<a name="buygo-v1-Product"></a>

### Product



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| description | [string](#string) |  |  |
| image_key | [string](#string) |  |  |
| image_url | [string](#string) |  |  |
| price_original | [string](#string) |  | Decimal string in the source currency. |
| exchange_rate | [string](#string) |  | Overrides. Empty or unset means &#34;use the group buy&#39;s&#34;. |
| rounding | [Rounding](#buygo-v1-Rounding) |  |  |
| price_final | [int64](#int64) |  | Converted TWD unit price. |
| source_url | [string](#string) |  |  |
| sort_order | [int32](#int32) |  |  |
| specs | [ProductSpec](#buygo-v1-ProductSpec) | repeated |  |
| vip_price_final | [int64](#int64) | optional | The VIP price of the product&#39;s original price (VP-01), like ProductSpec.vip_price_final. |
| proposer | [UserRef](#buygo-v1-UserRef) |  | Who proposed a member&#39;s product. Set only for the people who run the group buy. |
| member_proposed | [bool](#bool) |  | True for a product only its proposer and the people who run the group buy see (PX-18). |
| bundle | [ProductBundle](#buygo-v1-ProductBundle) |  | Set for a bundle product; unset for an ordinary one. |






<a name="buygo-v1-ProductBundle"></a>

### ProductBundle
The bundle settings of a bundle product: bought whole and split into its specs.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| opening | [BundleOpening](#buygo-v1-BundleOpening) |  |  |
| max_bundles | [int32](#int32) |  |  |
| price_total | [int64](#int64) |  | What one bundle costs in TWD: the pieces&#39; prices times their counts, added up (BD-07). |
| vip_price_total | [int64](#int64) | optional | The same at the VIP prices; only where vip_price_final is given (VP-08). |
| bundles | [BundleCount](#buygo-v1-BundleCount) | repeated | the opened ones, by number |






<a name="buygo-v1-ProductInput"></a>

### ProductInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | Required, at most 100 characters. |
| description | [string](#string) |  | At most 5,000 characters. |
| image_key | [string](#string) |  |  |
| external_image_url | [string](#string) |  | External image address: https:// only, at most 2,000 characters (UR-01). Used by agents that cannot upload. Ignored when image_key is set. |
| price_original | [string](#string) |  | Required; &#34;0&#34; is accepted. Decimal string: at most 2 decimal places, at most 10 integer digits, no sign, no currency symbol, no separators. |
| exchange_rate | [string](#string) |  | Override, decimal string with at most 6 decimal places. Empty means not overridden. |
| rounding | [Rounding](#buygo-v1-Rounding) |  |  |
| source_url | [string](#string) |  |  |
| specs | [SpecInput](#buygo-v1-SpecInput) | repeated | Empty means one default spec (on update: keep the existing default spec). A single spec with an empty name is the default spec. |
| bundle | [BundleInput](#buygo-v1-BundleInput) |  | Set for a bundle product (BD-01). Whether a product is one is fixed when it is added: an update of a bundle product must send it, an update of another product must not (BD-03). |






<a name="buygo-v1-ProductSpec"></a>

### ProductSpec



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  | Empty for the default spec. |
| is_default | [bool](#bool) |  | True for the single, unnamed spec of a product without variants. Clients hide the spec name and the spec choice for such a product. |
| max_quantity | [int32](#int32) | optional | Unset means unlimited. |
| per_person_limit | [int32](#int32) | optional | Unset means no per-person limit. |
| image_key | [string](#string) |  |  |
| image_url | [string](#string) |  |  |
| source_url | [string](#string) |  |  |
| sort_order | [int32](#int32) |  |  |
| ordered_quantity | [int32](#int32) |  | Sum of non-failed quantities across all orders. |
| remaining | [int32](#int32) | optional | max_quantity - ordered_quantity. Unset when unlimited. |
| price_original | [string](#string) |  | This spec&#39;s own original price in the group buy&#39;s source currency (decimal string, at most 2 decimals). Empty means it uses the product&#39;s price_original. Always empty for the default spec (PR-13). |
| price_final | [int64](#int64) |  | What one unit of this spec costs in TWD: the spec&#39;s own price_original (or the product&#39;s) converted with the product&#39;s effective rate and rounding (A-2). Equals the product&#39;s price_final when price_original is empty. Order unit prices come from this value. |
| vip_price_final | [int64](#int64) | optional | What one unit costs a VIP (VP-01); may be 0 or higher than price_final. Unset when there is no VIP price (the VIP then pays price_final), and hidden like vip_exchange_rate. |
| proxy_fee_final | [int64](#int64) |  | The fee of one unit of a proposed product under per-item pricing (PX-25); 0 for every other product. |
| vip_proxy_fee_final | [int64](#int64) | optional | The fee of one unit at the VIP price; unset and hidden like vip_price_final. |
| bundle_quantity | [int32](#int32) | optional | How many of this piece one bundle holds (BD-01). Set only on the specs of a bundle product. |






<a name="buygo-v1-Proposal"></a>

### Proposal
Something a member asks to have bought. Only its proposer and the people who run
the group buy read it (PX-22).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| group_buy_id | [string](#string) |  |  |
| proposer | [UserRef](#buygo-v1-UserRef) |  | Set only for the people who run the group buy. |
| url | [string](#string) |  | Empty once cleared. |
| name | [string](#string) |  |  |
| spec_name | [string](#string) |  |  |
| price_original | [string](#string) |  |  |
| source_currency | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |
| note | [string](#string) |  |  |
| status | [ProposalStatus](#buygo-v1-ProposalStatus) |  |  |
| version | [int32](#int32) |  | Goes up with every edit; a review sends it back. |
| reject_reason | [string](#string) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| decided_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| product_id | [string](#string) |  | The product made on acceptance; empty if it was deleted. |
| cancelled | [bool](#bool) |  | Accepted, but the member&#39;s order holds nothing of it any more. |
| converted | [bool](#bool) |  | Accepted, and the product is now listed for everyone. |






<a name="buygo-v1-ProposalInput"></a>

### ProposalInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  | Where to find it: https only. |
| name | [string](#string) |  |  |
| spec_name | [string](#string) |  |  |
| price_original | [string](#string) |  | In the group buy&#39;s source currency. |
| quantity | [int32](#int32) |  |  |
| note | [string](#string) |  |  |






<a name="buygo-v1-ProposeProductRequest"></a>

### ProposeProductRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| proposal | [ProposalInput](#buygo-v1-ProposalInput) |  |  |
| contact | [Contact](#buygo-v1-Contact) |  | Left out: the contact of an earlier proposal, or else of the order. The note is not used. |
| notice_agreed | [bool](#bool) |  | Required while the group buy has a notice and neither the order nor an earlier proposal agreed to it. |






<a name="buygo-v1-ProposeProductResponse"></a>

### ProposeProductResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal | [Proposal](#buygo-v1-Proposal) |  |  |






<a name="buygo-v1-ProxySettings"></a>

### ProxySettings
Whether members may propose things to be bought (PX-01).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposals_open | [bool](#bool) |  |  |
| pending_limit | [int32](#int32) |  | How many proposals of one member may wait for review: 1 to 50. 0 is saved as 20. |
| fee_kind | [ProxyFeeKind](#buygo-v1-ProxyFeeKind) |  | The fee charged on proposed products (PX-24), apart from the goods. Unspecified is saved as NONE. |
| fee_amount | [int64](#int64) |  | FIXED only: whole TWD per piece, 1 to 1,000,000,000. 0 otherwise. |
| fee_percent | [string](#string) |  | PERCENT only: decimal string greater than 0, at most 100, at most 2 decimals. Empty otherwise. A kind and a field that do not match, or a bad format, is InvalidArgument, never rounded. |






<a name="buygo-v1-RateRoundingTemplate"></a>

### RateRoundingTemplate



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| source_currency | [string](#string) |  |  |
| exchange_rate | [string](#string) |  |  |
| rounding | [Rounding](#buygo-v1-Rounding) |  |  |






<a name="buygo-v1-RejectPaymentRequest"></a>

### RejectPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| reason | [string](#string) |  |  |






<a name="buygo-v1-RejectPaymentResponse"></a>

### RejectPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-RejectProposalRequest"></a>

### RejectProposalRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal_id | [string](#string) |  |  |
| expected_version | [int32](#int32) |  |  |
| reason | [string](#string) |  | Optional, shown to the proposer: at most 200 characters. |






<a name="buygo-v1-RejectProposalResponse"></a>

### RejectProposalResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal | [Proposal](#buygo-v1-Proposal) |  |  |






<a name="buygo-v1-RemindUnpaidGroupBuyRequest"></a>

### RemindUnpaidGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |






<a name="buygo-v1-RemindUnpaidGroupBuyResponse"></a>

### RemindUnpaidGroupBuyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| recipient_count | [int32](#int32) |  | How many people a letter was recorded for. |






<a name="buygo-v1-RemoveGroupBuyVipRequest"></a>

### RemoveGroupBuyVipRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveGroupBuyVipResponse"></a>

### RemoveGroupBuyVipResponse







<a name="buygo-v1-RemoveManagerRequest"></a>

### RemoveManagerRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveManagerResponse"></a>

### RemoveManagerResponse







<a name="buygo-v1-RepriceOrdersRequest"></a>

### RepriceOrdersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| dry_run | [bool](#bool) |  |  |






<a name="buygo-v1-RepriceOrdersResponse"></a>

### RepriceOrdersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rows | [RepriceRow](#buygo-v1-RepriceRow) | repeated | Ordered by member name, then order id. |
| written | [bool](#bool) |  |  |
| old_goods_total | [int64](#int64) |  | Goods subtotal of all orders before and after re-pricing. |
| new_goods_total | [int64](#int64) |  |  |
| old_proxy_fee_total | [int64](#int64) |  | The proxy fees of all orders before and after re-pricing (PX-26). |
| new_proxy_fee_total | [int64](#int64) |  |  |






<a name="buygo-v1-RepriceRow"></a>

### RepriceRow



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| user | [UserRef](#buygo-v1-UserRef) |  |  |
| old_payable | [int64](#int64) |  |  |
| new_payable | [int64](#int64) |  |  |
| confirmed_amount | [int64](#int64) |  |  |
| new_difference | [int64](#int64) |  | new_payable - confirmed_amount. |
| pending_amount | [int64](#int64) |  | Sum of this order&#39;s pending payment records. |
| payable_change | [int64](#int64) |  | new_payable - old_payable. |






<a name="buygo-v1-RevokeManagerInviteRequest"></a>

### RevokeManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| invite_id | [string](#string) |  |  |






<a name="buygo-v1-RevokeManagerInviteResponse"></a>

### RevokeManagerInviteResponse







<a name="buygo-v1-Rounding"></a>

### Rounding



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| method | [RoundingMethod](#buygo-v1-RoundingMethod) |  |  |
| digit | [int32](#int32) |  | Round to 10^digit: 0 = ones, 1 = tens, 2 = hundreds. |






<a name="buygo-v1-SaveMyOrderRequest"></a>

### SaveMyOrderRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| items | [DesiredQuantity](#buygo-v1-DesiredQuantity) | repeated | Specs not listed keep their current quantity. |
| contact | [Contact](#buygo-v1-Contact) |  |  |
| pickup | [Pickup](#buygo-v1-Pickup) |  | Required while the order has no pickup yet and the group buy&#39;s pickup timing is AT_ORDER. |
| notice_agreed | [bool](#bool) |  | Required while the group buy has a notice and this order has no agreement time yet (the first save, or the first save by the member after a manager created the order). |
| open_bundles | [NewBundle](#buygo-v1-NewBundle) | repeated | Bundles to open with this save, at most 10, each with at least one piece. `items` naming a bundle listed here is INVALID_ARGUMENT, whether this request creates it or it already stands: claims in it go in `pieces`. |






<a name="buygo-v1-SaveMyOrderResponse"></a>

### SaveMyOrderResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  | Unset when the save removed the last item and the order was cancelled. |
| cancelled | [bool](#bool) |  |  |






<a name="buygo-v1-SendGroupBuyDiscordTestRequest"></a>

### SendGroupBuyDiscordTestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-SendGroupBuyDiscordTestResponse"></a>

### SendGroupBuyDiscordTestResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |






<a name="buygo-v1-SetGroupBuyDiscordWebhookRequest"></a>

### SetGroupBuyDiscordWebhookRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| webhook_url | [string](#string) |  | A https://discord.com/api/webhooks/... address; empty clears it. |






<a name="buygo-v1-SetGroupBuyDiscordWebhookResponse"></a>

### SetGroupBuyDiscordWebhookResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |






<a name="buygo-v1-SetGroupBuyVipRateRequest"></a>

### SetGroupBuyVipRateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  |  |
| vip_exchange_rate | [string](#string) |  | Decimal string like exchange_rate; empty clears the VIP rate. |






<a name="buygo-v1-SetGroupBuyVipRateResponse"></a>

### SetGroupBuyVipRateResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |
| repriced_products | [Product](#buygo-v1-Product) | repeated | The products whose VIP price (or price) changed. |






<a name="buygo-v1-SetOrderPickupRequest"></a>

### SetOrderPickupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| pickup | [Pickup](#buygo-v1-Pickup) |  | Unset leaves the pickup unchanged. |
| pickup_external_url | [string](#string) | optional | Individual convenience-store link for this member. Unset leaves it unchanged; set to an empty string to clear it. |






<a name="buygo-v1-SetOrderPickupResponse"></a>

### SetOrderPickupResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-SpecInput"></a>

### SpecInput



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Empty for a new spec. Always send the id of an existing spec, including the default spec. |
| name | [string](#string) |  | Empty only for the default spec, and then it must be the only spec in the request. At most 50 characters. |
| max_quantity | [int32](#int32) | optional |  |
| per_person_limit | [int32](#int32) | optional |  |
| image_key | [string](#string) |  |  |
| external_image_url | [string](#string) |  | External image address: https:// only, at most 2,000 characters (UR-01). Used by agents that cannot upload. Ignored when image_key is set. |
| source_url | [string](#string) |  |  |
| price_original | [string](#string) |  | This spec&#39;s own original price (decimal string, at most 2 decimals). Empty means it uses the product&#39;s price_original. Must be empty for the default spec (PR-13). |
| bundle_quantity | [int32](#int32) | optional | How many of this piece one bundle holds, 1 to 1,000. Required on every spec of a bundle product, which also needs its own price_original; must be unset otherwise (BD-01). |






<a name="buygo-v1-SpecQuantity"></a>

### SpecQuantity



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| spec_id | [string](#string) |  |  |
| quantity | [int32](#int32) |  |  |






<a name="buygo-v1-SpecSummaryRow"></a>

### SpecSummaryRow



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_id | [string](#string) |  |  |
| product_name | [string](#string) |  |  |
| spec_id | [string](#string) |  |  |
| spec_name | [string](#string) |  |  |
| max_quantity | [int32](#int32) | optional |  |
| quantities | [StatusQuantity](#buygo-v1-StatusQuantity) | repeated | Only statuses with a non-zero quantity. Failed items are included as their own status. |
| is_default | [bool](#bool) |  | True for the automatic single spec of a product without variants; show only the product name. |
| product_sort_order | [int32](#int32) |  | Rows are returned ordered by these two. |
| spec_sort_order | [int32](#int32) |  |  |
| member_proposed | [bool](#bool) |  | The product is one a member proposed, not yet listed for everyone. |
| bundle | [bool](#bool) |  | A piece of a bundle product: it moves with its whole bundle, never per spec (BD-37). |






<a name="buygo-v1-SpecTemplate"></a>

### SpecTemplate



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| spec_names | [string](#string) | repeated |  |






<a name="buygo-v1-StatusQuantity"></a>

### StatusQuantity



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [OrderItemStatus](#buygo-v1-OrderItemStatus) |  |  |
| quantity | [int32](#int32) |  |  |






<a name="buygo-v1-TrackingNumber"></a>

### TrackingNumber
The tracking number of one parcel (TN-01 to TN-07). No carrier and no link: the number is
whatever the organizer typed.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| number | [string](#string) |  | 1 to 40 characters after trimming. Not checked for format; the same number may appear twice. |
| note | [string](#string) |  | Optional, up to 30 characters after trimming, e.g. the carrier or which box. Empty when none. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-TransferGroupBuyRequest"></a>

### TransferGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| new_creator_user_id | [string](#string) |  |  |






<a name="buygo-v1-TransferGroupBuyResponse"></a>

### TransferGroupBuyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |






<a name="buygo-v1-UnconfirmCostShareRequest"></a>

### UnconfirmCostShareRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |






<a name="buygo-v1-UnconfirmCostShareResponse"></a>

### UnconfirmCostShareResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost | [Cost](#buygo-v1-Cost) |  |  |






<a name="buygo-v1-UpdateCostRequest"></a>

### UpdateCostRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost_id | [string](#string) |  |  |
| cost | [CostInput](#buygo-v1-CostInput) |  |  |






<a name="buygo-v1-UpdateCostResponse"></a>

### UpdateCostResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| cost | [Cost](#buygo-v1-Cost) |  |  |






<a name="buygo-v1-UpdateGroupBuyRequest"></a>

### UpdateGroupBuyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| settings | [GroupBuySettings](#buygo-v1-GroupBuySettings) |  | Replaces all settings. Send the full message. |






<a name="buygo-v1-UpdateGroupBuyResponse"></a>

### UpdateGroupBuyResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |
| repriced_products | [Product](#buygo-v1-Product) | repeated | Products whose TWD price changed because the rate or rounding changed. |






<a name="buygo-v1-UpdateGroupBuyStatusRequest"></a>

### UpdateGroupBuyStatusRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| status | [LifecycleStatus](#buygo-v1-LifecycleStatus) |  |  |
| new_deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | When reopening after the deadline passed: the new deadline. Unset with clear_deadline true removes the deadline. |
| clear_deadline | [bool](#bool) |  |  |






<a name="buygo-v1-UpdateGroupBuyStatusResponse"></a>

### UpdateGroupBuyStatusResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy | [GroupBuy](#buygo-v1-GroupBuy) |  |  |






<a name="buygo-v1-UpdateMyPaymentRequest"></a>

### UpdateMyPaymentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| payment_id | [string](#string) |  |  |
| payment | [PaymentInput](#buygo-v1-PaymentInput) |  |  |






<a name="buygo-v1-UpdateMyPaymentResponse"></a>

### UpdateMyPaymentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-UpdateMyPickupRequest"></a>

### UpdateMyPickupRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order_id | [string](#string) |  |  |
| pickup | [Pickup](#buygo-v1-Pickup) |  | Unset leaves the pickup unchanged (use with external_done). |
| external_done | [bool](#bool) |  | Report that the convenience-store system has been filled in. Requires a link to exist. |






<a name="buygo-v1-UpdateMyPickupResponse"></a>

### UpdateMyPickupResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-UpdateMyProposalRequest"></a>

### UpdateMyProposalRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal_id | [string](#string) |  |  |
| proposal | [ProposalInput](#buygo-v1-ProposalInput) |  |  |






<a name="buygo-v1-UpdateMyProposalResponse"></a>

### UpdateMyProposalResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal | [Proposal](#buygo-v1-Proposal) |  |  |






<a name="buygo-v1-UpdateOrderAdjustmentRequest"></a>

### UpdateOrderAdjustmentRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| adjustment_id | [string](#string) |  |  |
| label | [string](#string) |  |  |
| amount | [int64](#int64) |  |  |






<a name="buygo-v1-UpdateOrderAdjustmentResponse"></a>

### UpdateOrderAdjustmentResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| order | [Order](#buygo-v1-Order) |  |  |






<a name="buygo-v1-UpdateProductRequest"></a>

### UpdateProductRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product_id | [string](#string) |  |  |
| product | [ProductInput](#buygo-v1-ProductInput) |  |  |
| sort_order | [int32](#int32) | optional | Unset keeps the current position. |






<a name="buygo-v1-UpdateProductResponse"></a>

### UpdateProductResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| product | [Product](#buygo-v1-Product) |  |  |






<a name="buygo-v1-UpdateRateRoundingTemplateRequest"></a>

### UpdateRateRoundingTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate) |  |  |






<a name="buygo-v1-UpdateRateRoundingTemplateResponse"></a>

### UpdateRateRoundingTemplateResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [RateRoundingTemplate](#buygo-v1-RateRoundingTemplate) |  |  |






<a name="buygo-v1-UpdateSpecTemplateRequest"></a>

### UpdateSpecTemplateRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [SpecTemplate](#buygo-v1-SpecTemplate) |  |  |






<a name="buygo-v1-UpdateSpecTemplateResponse"></a>

### UpdateSpecTemplateResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| template | [SpecTemplate](#buygo-v1-SpecTemplate) |  |  |






<a name="buygo-v1-UpdateTrackingNumberRequest"></a>

### UpdateTrackingNumberRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tracking_number_id | [string](#string) |  |  |
| number | [string](#string) |  |  |
| note | [string](#string) |  |  |






<a name="buygo-v1-UpdateTrackingNumberResponse"></a>

### UpdateTrackingNumberResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tracking_numbers | [TrackingNumber](#buygo-v1-TrackingNumber) | repeated | As in AddTrackingNumberResponse. |






<a name="buygo-v1-WithdrawMyProposalRequest"></a>

### WithdrawMyProposalRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| proposal_id | [string](#string) |  |  |






<a name="buygo-v1-WithdrawMyProposalResponse"></a>

### WithdrawMyProposalResponse






 


<a name="buygo-v1-BundleOpening"></a>

### BundleOpening
Who may open a bundle of a bundle product.

| Name | Number | Description |
| ---- | ------ | ----------- |
| BUNDLE_OPENING_UNSPECIFIED | 0 |  |
| BUNDLE_OPENING_MANAGERS | 1 | only managers open one, and appoint its owner |
| BUNDLE_OPENING_MEMBERS | 2 | members may open one and own it |



<a name="buygo-v1-CostKind"></a>

### CostKind


| Name | Number | Description |
| ---- | ------ | ----------- |
| COST_KIND_UNSPECIFIED | 0 |  |
| COST_KIND_OVERSEAS_SHIPPING | 1 |  |
| COST_KIND_INTERNATIONAL_SHIPPING | 2 |  |
| COST_KIND_CUSTOMS | 3 |  |
| COST_KIND_OTHER | 4 |  |



<a name="buygo-v1-OrderFilter"></a>

### OrderFilter


| Name | Number | Description |
| ---- | ------ | ----------- |
| ORDER_FILTER_UNSPECIFIED | 0 |  |
| ORDER_FILTER_DELIVERABLE | 1 | Has items arrived domestically and not delivered. |
| ORDER_FILTER_NOT_FULLY_PAID | 2 | Payment status is unpaid or partial. |
| ORDER_FILTER_NO_PICKUP_CHOSEN | 3 |  |
| ORDER_FILTER_STORE_SYSTEM_PENDING | 4 | Store pickup via external link, not yet reported as filled in. |
| ORDER_FILTER_PAYMENT_PENDING | 5 | Has a pending payment record. |
| ORDER_FILTER_OVERPAID | 6 | Payment status is overpaid (shown as 應退). |



<a name="buygo-v1-OrderItemStatus"></a>

### OrderItemStatus
Fulfillment progress of one order item. Moves forward only; steps may be skipped.
Order: UNORDERED &lt; ORDERED &lt; ARRIVED_OVERSEAS &lt; SHIPPED_OVERSEAS &lt; ARRIVED_DOMESTIC &lt; DELIVERED.
FAILED can be entered from any state except DELIVERED and is final.

| Name | Number | Description |
| ---- | ------ | ----------- |
| ORDER_ITEM_STATUS_UNSPECIFIED | 0 |  |
| ORDER_ITEM_STATUS_UNORDERED | 1 |  |
| ORDER_ITEM_STATUS_ORDERED | 2 |  |
| ORDER_ITEM_STATUS_ARRIVED_OVERSEAS | 3 |  |
| ORDER_ITEM_STATUS_SHIPPED_OVERSEAS | 4 |  |
| ORDER_ITEM_STATUS_ARRIVED_DOMESTIC | 5 |  |
| ORDER_ITEM_STATUS_DELIVERED | 6 |  |
| ORDER_ITEM_STATUS_FAILED | 7 |  |



<a name="buygo-v1-PaymentTiming"></a>

### PaymentTiming
When the organizer collects money. Affects hints only, never amounts.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PAYMENT_TIMING_UNSPECIFIED | 0 |  |
| PAYMENT_TIMING_AT_ORDER | 1 |  |
| PAYMENT_TIMING_AT_DELIVERY | 2 |  |



<a name="buygo-v1-PickupInfoMode"></a>

### PickupInfoMode
How recipient details are collected for a pickup option.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PICKUP_INFO_MODE_UNSPECIFIED | 0 |  |
| PICKUP_INFO_MODE_COLLECT | 1 | Members fill store and recipient here. |
| PICKUP_INFO_MODE_EXTERNAL_LINK | 2 | Members fill them in the convenience-store system via a link. Store pickup only. |



<a name="buygo-v1-PickupTiming"></a>

### PickupTiming
When members choose how to receive their goods.

| Name | Number | Description |
| ---- | ------ | ----------- |
| PICKUP_TIMING_UNSPECIFIED | 0 |  |
| PICKUP_TIMING_AT_ORDER | 1 |  |
| PICKUP_TIMING_AT_ARRIVAL | 2 |  |



<a name="buygo-v1-PickupType"></a>

### PickupType


| Name | Number | Description |
| ---- | ------ | ----------- |
| PICKUP_TYPE_UNSPECIFIED | 0 |  |
| PICKUP_TYPE_SELF | 1 |  |
| PICKUP_TYPE_HOME | 2 |  |
| PICKUP_TYPE_STORE | 3 |  |



<a name="buygo-v1-PricingMode"></a>

### PricingMode


| Name | Number | Description |
| ---- | ------ | ----------- |
| PRICING_MODE_UNSPECIFIED | 0 |  |
| PRICING_MODE_PER_ITEM | 1 | Each product is converted and rounded to a TWD unit price; items pin that price when added. |
| PRICING_MODE_WHOLE_ORDER | 2 | The whole order&#39;s foreign subtotal is converted and rounded once. No pinned unit prices. |



<a name="buygo-v1-ProposalStatus"></a>

### ProposalStatus


| Name | Number | Description |
| ---- | ------ | ----------- |
| PROPOSAL_STATUS_UNSPECIFIED | 0 |  |
| PROPOSAL_STATUS_PENDING | 1 |  |
| PROPOSAL_STATUS_ACCEPTED | 2 |  |
| PROPOSAL_STATUS_REJECTED | 3 |  |



<a name="buygo-v1-ProxyFeeKind"></a>

### ProxyFeeKind


| Name | Number | Description |
| ---- | ------ | ----------- |
| PROXY_FEE_KIND_UNSPECIFIED | 0 |  |
| PROXY_FEE_KIND_NONE | 1 |  |
| PROXY_FEE_KIND_FIXED | 2 |  |
| PROXY_FEE_KIND_PERCENT | 3 |  |



<a name="buygo-v1-RoundingMethod"></a>

### RoundingMethod


| Name | Number | Description |
| ---- | ------ | ----------- |
| ROUNDING_METHOD_UNSPECIFIED | 0 |  |
| ROUNDING_METHOD_FLOOR | 1 |  |
| ROUNDING_METHOD_CEIL | 2 |  |
| ROUNDING_METHOD_ROUND | 3 | Half rounds up. |



<a name="buygo-v1-SplitMethod"></a>

### SplitMethod


| Name | Number | Description |
| ---- | ------ | ----------- |
| SPLIT_METHOD_UNSPECIFIED | 0 |  |
| SPLIT_METHOD_BY_AMOUNT | 1 |  |
| SPLIT_METHOD_PER_HEAD | 2 |  |
| SPLIT_METHOD_BY_QUANTITY | 3 |  |


 

 


<a name="buygo-v1-GroupBuyService"></a>

### GroupBuyService
GroupBuyService manages group buying projects, products, and pricing.

--- Group buy ---

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| CreateGroupBuy | [CreateGroupBuyRequest](#buygo-v1-CreateGroupBuyRequest) | [CreateGroupBuyResponse](#buygo-v1-CreateGroupBuyResponse) | CreateGroupBuy creates a draft group buy. The caller&#39;s favourite VIPs are copied onto its VIP list (rule VP-12). Access: Authenticated (organizer or sysadmin) |
| GetGroupBuy | [GetGroupBuyRequest](#buygo-v1-GetGroupBuyRequest) | [GetGroupBuyResponse](#buygo-v1-GetGroupBuyResponse) | GetGroupBuy returns one group buy with its products. Drafts are returned only to the creator, managers and sysadmins; archived ones also to members with an order in it (rule GB-06). Private settings are blanked for other callers (see GroupBuySettings and rule GB-19). One whose visibility is SIGNED_IN (GB-25) answers a guest UNAUTHENTICATED and returns nothing of it, but only when it is open or closed; a draft or archived one stays NOT_FOUND for a guest. Access: Public |
| ListGroupBuys | [ListGroupBuysRequest](#buygo-v1-ListGroupBuysRequest) | [ListGroupBuysResponse](#buygo-v1-ListGroupBuysResponse) | ListGroupBuys lists open and closed group buys for everyone, leaving out those whose visibility is SIGNED_IN (GB-25). Private settings are always blank here. Access: Public |
| ListManagerGroupBuys | [ListManagerGroupBuysRequest](#buygo-v1-ListManagerGroupBuysRequest) | [ListManagerGroupBuysResponse](#buygo-v1-ListManagerGroupBuysResponse) | ListManagerGroupBuys lists group buys the caller created or manages. Access: Authenticated |
| ListAllGroupBuys | [ListAllGroupBuysRequest](#buygo-v1-ListAllGroupBuysRequest) | [ListAllGroupBuysResponse](#buygo-v1-ListAllGroupBuysResponse) | ListAllGroupBuys lists every group buy including drafts and archived ones. Access: Admin only |
| UpdateGroupBuy | [UpdateGroupBuyRequest](#buygo-v1-UpdateGroupBuyRequest) | [UpdateGroupBuyResponse](#buygo-v1-UpdateGroupBuyResponse) | UpdateGroupBuy changes settings. It does not change status, products or managers. Rejected with FailedPrecondition when it removes a pickup type that any order has chosen (GB-20); when the stored status is not draft and no pickup option or no payment method would remain (GB-21); or when switching to whole-order pricing while any product overrides its rate or rounding (PR-12). The message says how many orders or which products. Access: Authenticated (creator or manager) |
| SetGroupBuyDiscordWebhook | [SetGroupBuyDiscordWebhookRequest](#buygo-v1-SetGroupBuyDiscordWebhookRequest) | [SetGroupBuyDiscordWebhookResponse](#buygo-v1-SetGroupBuyDiscordWebhookResponse) | SetGroupBuyDiscordWebhook sets or clears the Discord channel webhook the group buy posts to. Write-only: no response ever carries the address. Not for access tokens (rule TK-05). Access: Authenticated (creator or manager) |
| SendGroupBuyDiscordTest | [SendGroupBuyDiscordTestRequest](#buygo-v1-SendGroupBuyDiscordTestRequest) | [SendGroupBuyDiscordTestResponse](#buygo-v1-SendGroupBuyDiscordTestResponse) | SendGroupBuyDiscordTest sends one test message to the group buy&#39;s Discord channel (rule NT-32). The request carries no address: it posts to the stored one. Not for access tokens (rule TK-05). Access: Authenticated (creator or manager) |
| UpdateGroupBuyStatus | [UpdateGroupBuyStatusRequest](#buygo-v1-UpdateGroupBuyStatusRequest) | [UpdateGroupBuyStatusResponse](#buygo-v1-UpdateGroupBuyStatusResponse) | UpdateGroupBuyStatus opens, closes, reopens, archives or restores a group buy. Access: Authenticated (creator or manager; archive and restore: creator only) |
| DeleteGroupBuy | [DeleteGroupBuyRequest](#buygo-v1-DeleteGroupBuyRequest) | [DeleteGroupBuyResponse](#buygo-v1-DeleteGroupBuyResponse) | DeleteGroupBuy deletes a group buy that has no orders. Access: Authenticated (creator) |
| TransferGroupBuy | [TransferGroupBuyRequest](#buygo-v1-TransferGroupBuyRequest) | [TransferGroupBuyResponse](#buygo-v1-TransferGroupBuyResponse) | TransferGroupBuy makes another user the creator. The old creator becomes a manager. Not for access tokens (rule TK-05). Access: Authenticated (creator) |
| CreateManagerInvite | [CreateManagerInviteRequest](#buygo-v1-CreateManagerInviteRequest) | [CreateManagerInviteResponse](#buygo-v1-CreateManagerInviteResponse) | CreateManagerInvite creates an invite link. The secret is returned only here. Not for access tokens (rule TK-05). Access: Authenticated (creator) |
| RevokeManagerInvite | [RevokeManagerInviteRequest](#buygo-v1-RevokeManagerInviteRequest) | [RevokeManagerInviteResponse](#buygo-v1-RevokeManagerInviteResponse) | RevokeManagerInvite makes an invite link unusable. The invite must belong to a group buy. Access: Authenticated (creator) |
| RemoveManager | [RemoveManagerRequest](#buygo-v1-RemoveManagerRequest) | [RemoveManagerResponse](#buygo-v1-RemoveManagerResponse) | RemoveManager removes a manager. A manager may remove themself; favourite-manager lists are not changed. Access: Authenticated (creator; or a manager when user_id is the caller) |
| AddManagersFromFavorites | [AddManagersFromFavoritesRequest](#buygo-v1-AddManagersFromFavoritesRequest) | [AddManagersFromFavoritesResponse](#buygo-v1-AddManagersFromFavoritesResponse) | AddManagersFromFavorites makes users from the caller&#39;s favourite-manager list managers right away, with no invite. Every user_id must be on the caller&#39;s own list, otherwise nothing is added. Users who already are the creator or a manager are skipped. Not for access tokens (rule TK-05). Access: Authenticated (creator) |
| SetGroupBuyVipRate | [SetGroupBuyVipRateRequest](#buygo-v1-SetGroupBuyVipRateRequest) | [SetGroupBuyVipRateResponse](#buygo-v1-SetGroupBuyVipRateResponse) | SetGroupBuyVipRate sets or clears the quoted rate of VIP members and recomputes every product&#39;s VIP price. Lines already saved keep their unit price; whole-order amounts follow. Refused on an archived group buy. Access: Authenticated (creator) |
| ListGroupBuyVips | [ListGroupBuyVipsRequest](#buygo-v1-ListGroupBuyVipsRequest) | [ListGroupBuyVipsResponse](#buygo-v1-ListGroupBuyVipsResponse) | ListGroupBuyVips lists the group buy&#39;s VIP members by display name, then user id. Access: Authenticated (creator or manager) |
| AddGroupBuyVip | [AddGroupBuyVipRequest](#buygo-v1-AddGroupBuyVipRequest) | [AddGroupBuyVipResponse](#buygo-v1-AddGroupBuyVipResponse) | AddGroupBuyVip makes a user a VIP member; at most 200. Adding twice is not an error. Refused on an archived group buy. Access: Authenticated (creator) |
| RemoveGroupBuyVip | [RemoveGroupBuyVipRequest](#buygo-v1-RemoveGroupBuyVipRequest) | [RemoveGroupBuyVipResponse](#buygo-v1-RemoveGroupBuyVipResponse) | RemoveGroupBuyVip takes a user off the VIP list; NotFound when not on it. Refused on an archived group buy. Access: Authenticated (creator) |
| AddGroupBuyVipsFromFavorites | [AddGroupBuyVipsFromFavoritesRequest](#buygo-v1-AddGroupBuyVipsFromFavoritesRequest) | [AddGroupBuyVipsFromFavoritesResponse](#buygo-v1-AddGroupBuyVipsFromFavoritesResponse) | AddGroupBuyVipsFromFavorites makes users from the caller&#39;s own favourite-VIP list VIP members. Every user_id must be on that list, otherwise nothing is added. Access: Authenticated (creator) |
| AddProduct | [AddProductRequest](#buygo-v1-AddProductRequest) | [AddProductResponse](#buygo-v1-AddProductResponse) | AddProduct adds one product. With no specs given, a default spec (empty name, no limits) is created. A single spec with an empty name becomes the default spec with its limits. Access: Authenticated (creator or manager) |
| BatchAddProducts | [BatchAddProductsRequest](#buygo-v1-BatchAddProductsRequest) | [BatchAddProductsResponse](#buygo-v1-BatchAddProductsResponse) | BatchAddProducts adds many products at once, all or nothing. With dry_run it only validates. It does not compare the new products with the ones the group buy already has: a product sent twice is added twice. Intended for AI agents. Access: Authenticated (creator or manager) |
| UpdateProduct | [UpdateProductRequest](#buygo-v1-UpdateProductRequest) | [UpdateProductResponse](#buygo-v1-UpdateProductResponse) | UpdateProduct updates a product. Specs are matched by id: with id = update, without id = add, missing = delete (refused if any order item references it). An id that is not a spec of this product is rejected. Empty specs keep the existing default spec untouched (same id and limits); they are rejected when the product has named specs. A spec with an empty name always maps to the existing default spec, so the default spec is never deleted and recreated. Send back every existing id. Access: Authenticated (creator or manager) |
| DeleteProduct | [DeleteProductRequest](#buygo-v1-DeleteProductRequest) | [DeleteProductResponse](#buygo-v1-DeleteProductResponse) | DeleteProduct deletes a product that no order item references. Access: Authenticated (creator or manager) |
| ListPastBundles | [ListPastBundlesRequest](#buygo-v1-ListPastBundlesRequest) | [ListPastBundlesResponse](#buygo-v1-ListPastBundlesResponse) | The bundle products of the group buys I run, latest first, to copy from (BD-08). Only those of group buys the caller created or manages, a sysadmin included. Access: Authenticated |
| ListBundles | [ListBundlesRequest](#buygo-v1-ListBundlesRequest) | [ListBundlesResponse](#buygo-v1-ListBundlesResponse) | Every opened bundle of a group buy with its owner and who claimed what (BD-43). User IDs, orders, statuses and prices are for its managers only. Access: Authenticated |
| CancelMyBundle | [CancelMyBundleRequest](#buygo-v1-CancelMyBundleRequest) | [CancelMyBundleResponse](#buygo-v1-CancelMyBundleResponse) | Gives up a bundle nobody else has claimed from (BD-21). Access: Authenticated (the bundle&#39;s owner) |
| OpenBundle | [OpenBundleRequest](#buygo-v1-OpenBundleRequest) | [OpenBundleResponse](#buygo-v1-OpenBundleResponse) | Opens a bundle for the person who will own it (BD-12). Access: Authenticated (creator or manager) |
| AdvanceBundles | [AdvanceBundlesRequest](#buygo-v1-AdvanceBundlesRequest) | [AdvanceBundlesResponse](#buygo-v1-AdvanceBundlesResponse) | Moves whole bundles, or some of their pieces, to a later status (BD-36). Leaving &#34;unordered&#34; settles those not yet settled first (BD-32). Access: Authenticated (creator or manager) |
| FailBundle | [FailBundleRequest](#buygo-v1-FailBundleRequest) | [FailBundleResponse](#buygo-v1-FailBundleResponse) | Fails one whole bundle: every line in it (BD-38). No piece of it may be delivered. Access: Authenticated (creator or manager) |
| ChangeBundleOwner | [ChangeBundleOwnerRequest](#buygo-v1-ChangeBundleOwnerRequest) | [ChangeBundleOwnerResponse](#buygo-v1-ChangeBundleOwnerResponse) | Makes another member a bundle&#39;s owner (BD-23, BD-24). Once settled, the fallen lines move to the new owner at their price. Not once ordered. Access: Authenticated (creator or manager) |
| MoveBundleItem | [MoveBundleItemRequest](#buygo-v1-MoveBundleItemRequest) | [MoveBundleItemResponse](#buygo-v1-MoveBundleItemResponse) | Moves all or part of a line in a settled, not yet ordered bundle to another member (BD-39). Access: Authenticated (creator or manager) |
| PreviewBundleChange | [PreviewBundleChangeRequest](#buygo-v1-PreviewBundleChangeRequest) | [PreviewBundleChangeResponse](#buygo-v1-PreviewBundleChangeResponse) | What appointing an owner, changing one or moving a piece would do, computed as the write does, without changing anything (BD-53). Access: Authenticated (creator or manager) |
| SaveMyOrder | [SaveMyOrderRequest](#buygo-v1-SaveMyOrderRequest) | [SaveMyOrderResponse](#buygo-v1-SaveMyOrderResponse) | SaveMyOrder creates or changes the caller&#39;s single order in a group buy. Send the total quantity wanted per spec; the server works out what to add or remove. Access: Authenticated |
| GetMyGroupBuyOrder | [GetMyGroupBuyOrderRequest](#buygo-v1-GetMyGroupBuyOrderRequest) | [GetMyGroupBuyOrderResponse](#buygo-v1-GetMyGroupBuyOrderResponse) | GetMyGroupBuyOrder returns the caller&#39;s order in one group buy, if any. Access: Authenticated |
| GetMyOrders | [GetMyOrdersRequest](#buygo-v1-GetMyOrdersRequest) | [GetMyOrdersResponse](#buygo-v1-GetMyOrdersResponse) | GetMyOrders lists the caller&#39;s orders across group buys. Access: Authenticated |
| UpdateMyPickup | [UpdateMyPickupRequest](#buygo-v1-UpdateMyPickupRequest) | [UpdateMyPickupResponse](#buygo-v1-UpdateMyPickupResponse) | UpdateMyPickup sets or changes how the caller receives the goods, or reports that the convenience-store system has been filled in. Allowed before the goods arrive, also when the pickup timing is AT_ARRIVAL (PK-04). Refused once the group buy is archived (PK-06). Access: Authenticated (order owner) |
| CancelOrder | [CancelOrderRequest](#buygo-v1-CancelOrderRequest) | [CancelOrderResponse](#buygo-v1-CancelOrderResponse) | CancelOrder removes the caller&#39;s order. Allowed only while every non-failed item is unordered, the group buy is open, no payment record is confirmed and no cost share is confirmed. Access: Authenticated (order owner) |
| AddMyPayment | [AddMyPaymentRequest](#buygo-v1-AddMyPaymentRequest) | [AddMyPaymentResponse](#buygo-v1-AddMyPaymentResponse) | AddMyPayment reports a payment. It starts as pending. At most 10 pending records per order. Access: Authenticated (order owner) |
| UpdateMyPayment | [UpdateMyPaymentRequest](#buygo-v1-UpdateMyPaymentRequest) | [UpdateMyPaymentResponse](#buygo-v1-UpdateMyPaymentResponse) | UpdateMyPayment edits one of the caller&#39;s pending payment records. Access: Authenticated (order owner) |
| DeleteMyPayment | [DeleteMyPaymentRequest](#buygo-v1-DeleteMyPaymentRequest) | [DeleteMyPaymentResponse](#buygo-v1-DeleteMyPaymentResponse) | DeleteMyPayment deletes one of the caller&#39;s pending payment records. Access: Authenticated (order owner) |
| ProposeProduct | [ProposeProductRequest](#buygo-v1-ProposeProductRequest) | [ProposeProductResponse](#buygo-v1-ProposeProductResponse) | ProposeProduct asks the organizer to buy something (PX-02 to PX-06). Access: Authenticated |
| UpdateMyProposal | [UpdateMyProposalRequest](#buygo-v1-UpdateMyProposalRequest) | [UpdateMyProposalResponse](#buygo-v1-UpdateMyProposalResponse) | UpdateMyProposal rewrites a pending proposal while the group buy is open (PX-07). Access: Authenticated (proposer) |
| WithdrawMyProposal | [WithdrawMyProposalRequest](#buygo-v1-WithdrawMyProposalRequest) | [WithdrawMyProposalResponse](#buygo-v1-WithdrawMyProposalResponse) | WithdrawMyProposal deletes a pending proposal, until the group buy is archived (PX-07). Access: Authenticated (proposer) |
| ListMyProposals | [ListMyProposalsRequest](#buygo-v1-ListMyProposalsRequest) | [ListMyProposalsResponse](#buygo-v1-ListMyProposalsResponse) | ListMyProposals lists the caller&#39;s proposals in a group buy. Access: Authenticated |
| ListProposals | [ListProposalsRequest](#buygo-v1-ListProposalsRequest) | [ListProposalsResponse](#buygo-v1-ListProposalsResponse) | ListProposals lists every proposal of a group buy. Access: Authenticated (creator or manager) |
| AcceptProposal | [AcceptProposalRequest](#buygo-v1-AcceptProposalRequest) | [AcceptProposalResponse](#buygo-v1-AcceptProposalResponse) | AcceptProposal turns a pending proposal into a product and a line in the proposer&#39;s order (PX-08 to PX-14). Access: Authenticated (creator or manager) |
| RejectProposal | [RejectProposalRequest](#buygo-v1-RejectProposalRequest) | [RejectProposalResponse](#buygo-v1-RejectProposalResponse) | RejectProposal refuses a pending proposal (PX-15). Access: Authenticated (creator or manager) |
| ConvertProposedProduct | [ConvertProposedProductRequest](#buygo-v1-ConvertProposedProductRequest) | [ConvertProposedProductResponse](#buygo-v1-ConvertProposedProductResponse) | ConvertProposedProduct lists a proposed product for everyone (PX-32, PX-33). It cannot be turned back. Access: Authenticated (creator or manager) |
| ListGroupBuyOrders | [ListGroupBuyOrdersRequest](#buygo-v1-ListGroupBuyOrdersRequest) | [ListGroupBuyOrdersResponse](#buygo-v1-ListGroupBuyOrdersResponse) | ListGroupBuyOrders lists orders of a group buy with member names and money summaries. Access: Authenticated (creator or manager) |
| GetOrder | [GetOrderRequest](#buygo-v1-GetOrderRequest) | [GetOrderResponse](#buygo-v1-GetOrderResponse) | GetOrder returns one order in full for the manager screens. Access: Authenticated (creator or manager) |
| GetOrderByPickupCode | [GetOrderByPickupCodeRequest](#buygo-v1-GetOrderByPickupCodeRequest) | [GetOrderByPickupCodeResponse](#buygo-v1-GetOrderByPickupCodeResponse) | GetOrderByPickupCode finds the order a scanned pickup code belongs to (QR-04). An unknown code and a caller who does not manage that group buy get the same NotFound. Access: Authenticated (creator or manager of the order&#39;s group buy) |
| AdjustOrder | [AdjustOrderRequest](#buygo-v1-AdjustOrderRequest) | [AdjustOrderResponse](#buygo-v1-AdjustOrderResponse) | AdjustOrder changes a member&#39;s unordered items on their behalf. Works after the deadline. Bound by the spec&#39;s max quantity, not by the per-person limit. Creates the order if the member has none. Access: Authenticated (creator or manager) |
| SetOrderPickup | [SetOrderPickupRequest](#buygo-v1-SetOrderPickupRequest) | [SetOrderPickupResponse](#buygo-v1-SetOrderPickupResponse) | SetOrderPickup sets a member&#39;s pickup details on their behalf, or gives them an individual convenience-store link. Access: Authenticated (creator or manager) |
| AddOrderAdjustment | [AddOrderAdjustmentRequest](#buygo-v1-AddOrderAdjustmentRequest) | [AddOrderAdjustmentResponse](#buygo-v1-AddOrderAdjustmentResponse) | AddOrderAdjustment adds a per-order extra charge or discount. Access: Authenticated (creator or manager) |
| UpdateOrderAdjustment | [UpdateOrderAdjustmentRequest](#buygo-v1-UpdateOrderAdjustmentRequest) | [UpdateOrderAdjustmentResponse](#buygo-v1-UpdateOrderAdjustmentResponse) | UpdateOrderAdjustment edits an adjustment. Access: Authenticated (creator or manager) |
| DeleteOrderAdjustment | [DeleteOrderAdjustmentRequest](#buygo-v1-DeleteOrderAdjustmentRequest) | [DeleteOrderAdjustmentResponse](#buygo-v1-DeleteOrderAdjustmentResponse) | DeleteOrderAdjustment removes an adjustment. Access: Authenticated (creator or manager) |
| AddTrackingNumber | [AddTrackingNumberRequest](#buygo-v1-AddTrackingNumberRequest) | [AddTrackingNumberResponse](#buygo-v1-AddTrackingNumberResponse) | AddTrackingNumber records the tracking number of a parcel: one sent from overseas belongs to the group buy, one sent domestically to an order (TN-01). It changes no item status. Also allowed on an archived group buy (TN-06). Access: Authenticated (creator or manager) |
| UpdateTrackingNumber | [UpdateTrackingNumberRequest](#buygo-v1-UpdateTrackingNumberRequest) | [UpdateTrackingNumberResponse](#buygo-v1-UpdateTrackingNumberResponse) | UpdateTrackingNumber edits a tracking number and its note. Access: Authenticated (creator or manager) |
| DeleteTrackingNumber | [DeleteTrackingNumberRequest](#buygo-v1-DeleteTrackingNumberRequest) | [DeleteTrackingNumberResponse](#buygo-v1-DeleteTrackingNumberResponse) | DeleteTrackingNumber removes a tracking number. Access: Authenticated (creator or manager) |
| AddOrderPayment | [AddOrderPaymentRequest](#buygo-v1-AddOrderPaymentRequest) | [AddOrderPaymentResponse](#buygo-v1-AddOrderPaymentResponse) | AddOrderPayment records a payment on the member&#39;s behalf, already confirmed. A negative amount records a refund. Access: Authenticated (creator or manager) |
| ConfirmPayment | [ConfirmPaymentRequest](#buygo-v1-ConfirmPaymentRequest) | [ConfirmPaymentResponse](#buygo-v1-ConfirmPaymentResponse) | ConfirmPayment confirms one payment record. Access: Authenticated (creator or manager) |
| RejectPayment | [RejectPaymentRequest](#buygo-v1-RejectPaymentRequest) | [RejectPaymentResponse](#buygo-v1-RejectPaymentResponse) | RejectPayment rejects one payment record, with an optional reason. Access: Authenticated (creator or manager) |
| GetSpecSummary | [GetSpecSummaryRequest](#buygo-v1-GetSpecSummaryRequest) | [GetSpecSummaryResponse](#buygo-v1-GetSpecSummaryResponse) | GetSpecSummary returns, for every spec, the quantity in each item status. Access: Authenticated (creator or manager) |
| PreviewAdvance | [PreviewAdvanceRequest](#buygo-v1-PreviewAdvanceRequest) | [PreviewAdvanceResponse](#buygo-v1-PreviewAdvanceResponse) | PreviewAdvance returns who would receive each quantity, earliest order time first, without changing anything. Access: Authenticated (creator or manager) |
| AdvanceStatus | [AdvanceStatusRequest](#buygo-v1-AdvanceStatusRequest) | [AdvanceStatusResponse](#buygo-v1-AdvanceStatusResponse) | AdvanceStatus moves quantities of several specs from one status to a later one. This is the primary manager operation. All lines succeed or nothing changes. Access: Authenticated (creator or manager) |
| FailSpecItems | [FailSpecItemsRequest](#buygo-v1-FailSpecItemsRequest) | [FailSpecItemsResponse](#buygo-v1-FailSpecItemsResponse) | FailSpecItems marks quantities of several specs as failed, latest order time first. In the batch screen this is what choosing &#34;failed&#34; as the target status calls. Access: Authenticated (creator or manager) |
| FailOrderItem | [FailOrderItemRequest](#buygo-v1-FailOrderItemRequest) | [FailOrderItemResponse](#buygo-v1-FailOrderItemResponse) | FailOrderItem marks one order item, or part of it, as failed. Access: Authenticated (creator or manager) |
| MarkOrderDelivered | [MarkOrderDeliveredRequest](#buygo-v1-MarkOrderDeliveredRequest) | [MarkOrderDeliveredResponse](#buygo-v1-MarkOrderDeliveredResponse) | MarkOrderDelivered hands goods to one member: marks items of one order as delivered. By default all items that arrived domestically. Listing earlier items (ORDERED or later) is the overseas handover (IT-16): managers only, nothing extra is recorded on the order. Access: Authenticated (creator or manager) |
| ListCosts | [ListCostsRequest](#buygo-v1-ListCostsRequest) | [ListCostsResponse](#buygo-v1-ListCostsResponse) | ListCosts lists the costs recorded on a group buy. Access: Authenticated (creator or manager) |
| AddCost | [AddCostRequest](#buygo-v1-AddCostRequest) | [AddCostResponse](#buygo-v1-AddCostResponse) | AddCost records an expense. Not shared with members unless shared is set. Access: Authenticated (creator or manager) |
| UpdateCost | [UpdateCostRequest](#buygo-v1-UpdateCostRequest) | [UpdateCostResponse](#buygo-v1-UpdateCostResponse) | UpdateCost edits a cost whose sharing is not confirmed. Access: Authenticated (creator or manager) |
| DeleteCost | [DeleteCostRequest](#buygo-v1-DeleteCostRequest) | [DeleteCostResponse](#buygo-v1-DeleteCostResponse) | DeleteCost deletes a cost whose sharing is not confirmed. Access: Authenticated (creator or manager) |
| PreviewCostShare | [PreviewCostShareRequest](#buygo-v1-PreviewCostShareRequest) | [PreviewCostShareResponse](#buygo-v1-PreviewCostShareResponse) | PreviewCostShare returns how a cost would be split right now, without changing anything. Never use it to show confirmed shares: those come from Cost.confirmed_shares in ListCosts. Access: Authenticated (creator or manager) |
| ConfirmCostShare | [ConfirmCostShareRequest](#buygo-v1-ConfirmCostShareRequest) | [ConfirmCostShareResponse](#buygo-v1-ConfirmCostShareResponse) | ConfirmCostShare freezes each member&#39;s share and adds it to what they owe. Access: Authenticated (creator or manager) |
| UnconfirmCostShare | [UnconfirmCostShareRequest](#buygo-v1-UnconfirmCostShareRequest) | [UnconfirmCostShareResponse](#buygo-v1-UnconfirmCostShareResponse) | UnconfirmCostShare removes the frozen shares so the cost can be edited again. Access: Authenticated (creator or manager) |
| RepriceOrders | [RepriceOrdersRequest](#buygo-v1-RepriceOrdersRequest) | [RepriceOrdersResponse](#buygo-v1-RepriceOrdersResponse) | RepriceOrders re-prices every non-failed item at the products&#39; current TWD price. Per-item pricing only. With dry_run it only returns the changes. Access: Authenticated (creator or manager) |
| RemindUnpaidGroupBuy | [RemindUnpaidGroupBuyRequest](#buygo-v1-RemindUnpaidGroupBuyRequest) | [RemindUnpaidGroupBuyResponse](#buygo-v1-RemindUnpaidGroupBuyResponse) | RemindUnpaidGroupBuy mails every member who still has something to pay and report and can be mailed (confirmed address, letters on), once in 24 hours. FailedPrecondition for a draft or archived group buy, within 24 hours of the last time, when the site sends no mail, or when nobody who owes can be mailed (which does not use up the 24 hours). Access: Authenticated (creator or manager) |
| GetProfitSummary | [GetProfitSummaryRequest](#buygo-v1-GetProfitSummaryRequest) | [GetProfitSummaryResponse](#buygo-v1-GetProfitSummaryResponse) | GetProfitSummary returns revenue, costs and profit. Access: Authenticated (creator or manager) |
| ListRateRoundingTemplates | [ListRateRoundingTemplatesRequest](#buygo-v1-ListRateRoundingTemplatesRequest) | [ListRateRoundingTemplatesResponse](#buygo-v1-ListRateRoundingTemplatesResponse) | ListRateRoundingTemplates lists site-wide rate and rounding templates. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| CreateRateRoundingTemplate | [CreateRateRoundingTemplateRequest](#buygo-v1-CreateRateRoundingTemplateRequest) | [CreateRateRoundingTemplateResponse](#buygo-v1-CreateRateRoundingTemplateResponse) | CreateRateRoundingTemplate creates a template. Access: Admin only |
| UpdateRateRoundingTemplate | [UpdateRateRoundingTemplateRequest](#buygo-v1-UpdateRateRoundingTemplateRequest) | [UpdateRateRoundingTemplateResponse](#buygo-v1-UpdateRateRoundingTemplateResponse) | UpdateRateRoundingTemplate edits a template. Group buys that copied it are unaffected. Access: Admin only |
| DeleteRateRoundingTemplate | [DeleteRateRoundingTemplateRequest](#buygo-v1-DeleteRateRoundingTemplateRequest) | [DeleteRateRoundingTemplateResponse](#buygo-v1-DeleteRateRoundingTemplateResponse) | DeleteRateRoundingTemplate deletes a template. Access: Admin only |
| ListSpecTemplates | [ListSpecTemplatesRequest](#buygo-v1-ListSpecTemplatesRequest) | [ListSpecTemplatesResponse](#buygo-v1-ListSpecTemplatesResponse) | ListSpecTemplates lists site-wide spec-name templates. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| CreateSpecTemplate | [CreateSpecTemplateRequest](#buygo-v1-CreateSpecTemplateRequest) | [CreateSpecTemplateResponse](#buygo-v1-CreateSpecTemplateResponse) | CreateSpecTemplate creates a template. Access: Admin only |
| UpdateSpecTemplate | [UpdateSpecTemplateRequest](#buygo-v1-UpdateSpecTemplateRequest) | [UpdateSpecTemplateResponse](#buygo-v1-UpdateSpecTemplateResponse) | UpdateSpecTemplate edits a template. Products that copied it are unaffected. Access: Admin only |
| DeleteSpecTemplate | [DeleteSpecTemplateRequest](#buygo-v1-DeleteSpecTemplateRequest) | [DeleteSpecTemplateResponse](#buygo-v1-DeleteSpecTemplateResponse) | DeleteSpecTemplate deletes a template. Access: Admin only |

 



<a name="buygo_v1_upload-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## buygo/v1/upload.proto



<a name="buygo-v1-UploadImageRequest"></a>

### UploadImageRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| purpose | [ImagePurpose](#buygo-v1-ImagePurpose) |  |  |
| image | [bytes](#bytes) |  | The file: JPEG, PNG or WebP, at most 10 MiB and 40 megapixels. Pictures that take more than 180 MiB of memory to read (16-bit PNG, progressive JPEG) are refused below that size. |






<a name="buygo-v1-UploadImageResponse"></a>

### UploadImageResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| image_key | [string](#string) |  | Store this key on the group buy, event, product or spec. |
| public_url | [string](#string) |  | Where the image can be seen. |





 


<a name="buygo-v1-ImagePurpose"></a>

### ImagePurpose


| Name | Number | Description |
| ---- | ------ | ----------- |
| IMAGE_PURPOSE_UNSPECIFIED | 0 |  |
| IMAGE_PURPOSE_COVER | 1 |  |
| IMAGE_PURPOSE_PRODUCT | 2 |  |
| IMAGE_PURPOSE_SPEC | 3 |  |


 

 


<a name="buygo-v1-UploadService"></a>

### UploadService
UploadService takes the images of group buys, events, products and specs.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| UploadImage | [UploadImageRequest](#buygo-v1-UploadImageRequest) | [UploadImageResponse](#buygo-v1-UploadImageResponse) | UploadImage checks an image, turns it into the WebP the site shows and stores it. Attach the returned key to a group buy, event, product or spec afterwards; only the uploader can. The stored image is upright, at most 1600 pixels on its long edge, and carries no metadata such as where it was taken. Requests to this service may be up to 14 MiB (others: 1 MiB), so that a 10 MiB file also fits as base64 in JSON. At most 100 images per user in any 24 hours (ResourceExhausted after that); refused ones do not count. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |

 



<a name="buygo_v1_user-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## buygo/v1/user.proto



<a name="buygo-v1-AcceptManagerInviteRequest"></a>

### AcceptManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The secret part of the invite link. |






<a name="buygo-v1-AcceptManagerInviteResponse"></a>

### AcceptManagerInviteResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  | Exactly one is set: where the caller is now a manager. |
| event_id | [string](#string) |  |  |






<a name="buygo-v1-AccessToken"></a>

### AccessToken



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| name | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| revoked_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| last_used_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-AddFavoriteManagerRequest"></a>

### AddFavoriteManagerRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-AddFavoriteManagerResponse"></a>

### AddFavoriteManagerResponse







<a name="buygo-v1-AddFavoriteVipRequest"></a>

### AddFavoriteVipRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-AddFavoriteVipResponse"></a>

### AddFavoriteVipResponse







<a name="buygo-v1-AdminUser"></a>

### AdminUser
A user as seen by a sysadmin.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| display_name | [string](#string) |  |  |
| email | [string](#string) |  |  |
| role | [UserRole](#buygo-v1-UserRole) |  |  |
| linked_providers | [LoginProvider](#buygo-v1-LoginProvider) | repeated |  |
| suspended_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| group_buys_created | [int32](#int32) |  |  |
| events_created | [int32](#int32) |  |  |
| managed_count | [int32](#int32) |  | Number of group buys and events where this user is a manager but not the creator. |






<a name="buygo-v1-Announcement"></a>

### Announcement



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| title | [string](#string) |  |  |
| body | [string](#string) |  | Plain text. Line breaks are kept. |
| pinned | [bool](#bool) |  |  |
| starts_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| ends_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Unset means it never ends. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-ConfirmEmailRequest"></a>

### ConfirmEmailRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The token of the link in the confirmation letter. |






<a name="buygo-v1-ConfirmEmailResponse"></a>

### ConfirmEmailResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  |  |






<a name="buygo-v1-CreateAccessTokenRequest"></a>

### CreateAccessTokenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| expires_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  | Must be in the future and at most one year away. |






<a name="buygo-v1-CreateAccessTokenResponse"></a>

### CreateAccessTokenResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [AccessToken](#buygo-v1-AccessToken) |  |  |
| plaintext | [string](#string) |  | Shown once. Send it as &#34;Authorization: Bearer &lt;plaintext&gt;&#34;. |






<a name="buygo-v1-CreateAnnouncementRequest"></a>

### CreateAnnouncementRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| title | [string](#string) |  |  |
| body | [string](#string) |  |  |
| pinned | [bool](#bool) |  |  |
| starts_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| ends_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-CreateAnnouncementResponse"></a>

### CreateAnnouncementResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| announcement | [Announcement](#buygo-v1-Announcement) |  |  |






<a name="buygo-v1-DeleteAnnouncementRequest"></a>

### DeleteAnnouncementRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-DeleteAnnouncementResponse"></a>

### DeleteAnnouncementResponse







<a name="buygo-v1-DeleteMeRequest"></a>

### DeleteMeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| confirm_display_name | [string](#string) |  | The caller&#39;s current display name, typed by the caller to confirm. |






<a name="buygo-v1-DeleteMeResponse"></a>

### DeleteMeResponse







<a name="buygo-v1-DeletionBlocker"></a>

### DeletionBlocker



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [DeletionBlockerKind](#buygo-v1-DeletionBlockerKind) |  |  |
| group_buy_id | [string](#string) |  | At most one is set: the group buy or event this is about. |
| event_id | [string](#string) |  |  |
| title | [string](#string) |  | The title of that group buy or event. |






<a name="buygo-v1-GetHomeFeaturedRequest"></a>

### GetHomeFeaturedRequest







<a name="buygo-v1-GetHomeFeaturedResponse"></a>

### GetHomeFeaturedResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_buy_id | [string](#string) |  | At most one is set. Both unset means there is nothing open. |
| event_id | [string](#string) |  |  |
| title | [string](#string) |  |  |
| cover_image_url | [string](#string) |  |  |
| creator_display_name | [string](#string) |  |  |
| deadline | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| item_count | [int32](#int32) |  | Number of products (group buy) or items (event). |
| takes_proposals | [bool](#bool) |  | Members may propose products in this group buy (PX-01); false for an event. |






<a name="buygo-v1-GetManagerInviteRequest"></a>

### GetManagerInviteRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The secret from the invite link. |






<a name="buygo-v1-GetManagerInviteResponse"></a>

### GetManagerInviteResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [ManagerInviteKind](#buygo-v1-ManagerInviteKind) |  | Whether the invite is for a group buy or an event. |
| title | [string](#string) |  | The title of that group buy or event. May be empty if it has none yet. |
| inviter | [UserRef](#buygo-v1-UserRef) |  | The user who created the invite. |






<a name="buygo-v1-GetMeRequest"></a>

### GetMeRequest







<a name="buygo-v1-GetMeResponse"></a>

### GetMeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  | Unset when the caller is not signed in. |
| default_time_zone | [string](#string) |  | IANA name of this deployment&#39;s default time zone, for guests too. Clients show times in the device&#39;s zone and add the offset when it differs from this one. |
| contact_url | [string](#string) |  | https address for reaching whoever runs this site, for guests too; shown on the privacy and terms pages. Empty when the deployment has none (development only). |






<a name="buygo-v1-GetMyDeletionBlockersRequest"></a>

### GetMyDeletionBlockersRequest







<a name="buygo-v1-GetMyDeletionBlockersResponse"></a>

### GetMyDeletionBlockersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| blockers | [DeletionBlocker](#buygo-v1-DeletionBlocker) | repeated | In the order of the kinds. One order can be listed twice: not received and not paid. |






<a name="buygo-v1-GetMyTodosRequest"></a>

### GetMyTodosRequest







<a name="buygo-v1-GetMyTodosResponse"></a>

### GetMyTodosResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| todos | [Todo](#buygo-v1-Todo) | repeated |  |






<a name="buygo-v1-ListAccessTokensRequest"></a>

### ListAccessTokensRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListAccessTokensResponse"></a>

### ListAccessTokensResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tokens | [AccessToken](#buygo-v1-AccessToken) | repeated | Newest first, then by id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListAnnouncementsRequest"></a>

### ListAnnouncementsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| include_inactive | [bool](#bool) |  | Sysadmin only: also return scheduled and ended announcements. |






<a name="buygo-v1-ListAnnouncementsResponse"></a>

### ListAnnouncementsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| announcements | [Announcement](#buygo-v1-Announcement) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListFavoriteManagersRequest"></a>

### ListFavoriteManagersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListFavoriteManagersResponse"></a>

### ListFavoriteManagersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [UserRef](#buygo-v1-UserRef) | repeated | Ordered by display name, then by user id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListFavoriteVipsRequest"></a>

### ListFavoriteVipsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |






<a name="buygo-v1-ListFavoriteVipsResponse"></a>

### ListFavoriteVipsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [UserRef](#buygo-v1-UserRef) | repeated | Ordered by display name, then by user id. |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-ListUsersRequest"></a>

### ListUsersRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| page | [Page](#buygo-v1-Page) |  |  |
| query | [string](#string) |  | Matches display name or email, case-insensitively. |
| role | [UserRole](#buygo-v1-UserRole) |  | Unspecified means all roles. |
| suspended_only | [bool](#bool) |  |  |






<a name="buygo-v1-ListUsersResponse"></a>

### ListUsersResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [AdminUser](#buygo-v1-AdminUser) | repeated |  |
| page_info | [PageInfo](#buygo-v1-PageInfo) |  |  |






<a name="buygo-v1-LookupUserRequest"></a>

### LookupUserRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-LookupUserResponse"></a>

### LookupUserResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [UserRef](#buygo-v1-UserRef) |  |  |






<a name="buygo-v1-Me"></a>

### Me
The caller&#39;s own account.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| display_name | [string](#string) |  |  |
| avatar_url | [string](#string) |  |  |
| email | [string](#string) |  |  |
| role | [UserRole](#buygo-v1-UserRole) |  |  |
| linked_providers | [LoginProvider](#buygo-v1-LoginProvider) | repeated |  |
| manages_anything | [bool](#bool) |  | True for organizers, sysadmins, and anyone who is creator or manager of at least one group buy or event. The client shows the management entry only when this is true. |
| default_contact | [Contact](#buygo-v1-Contact) |  | Default contact prefilled on new orders and registrations. May be unset. |
| created_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| email_confirmed | [bool](#bool) |  | Whether email is one the site may send notifications to: it came verified from Discord or Google, or its owner used the confirmation link. |
| pending_email | [string](#string) |  | The address waiting for its confirmation link, empty when there is none. Until it is confirmed, mail still goes to email. |
| notify_activity | [bool](#bool) |  | Mail about the caller&#39;s own orders, registrations and what they run. |
| notify_deadline | [bool](#bool) |  | Mail before a group buy closes. |
| mail_enabled | [bool](#bool) |  | False while the site sends no mail at all. |






<a name="buygo-v1-RemoveFavoriteManagerRequest"></a>

### RemoveFavoriteManagerRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveFavoriteManagerResponse"></a>

### RemoveFavoriteManagerResponse







<a name="buygo-v1-RemoveFavoriteVipRequest"></a>

### RemoveFavoriteVipRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |






<a name="buygo-v1-RemoveFavoriteVipResponse"></a>

### RemoveFavoriteVipResponse







<a name="buygo-v1-RequestEmailConfirmationRequest"></a>

### RequestEmailConfirmationRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| email | [string](#string) |  | The address to confirm. Empty sends the letter again to the pending address, or else to the current unconfirmed one. |






<a name="buygo-v1-RequestEmailConfirmationResponse"></a>

### RequestEmailConfirmationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  |  |






<a name="buygo-v1-RevokeAccessTokenRequest"></a>

### RevokeAccessTokenRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="buygo-v1-RevokeAccessTokenResponse"></a>

### RevokeAccessTokenResponse







<a name="buygo-v1-SetUserSuspendedRequest"></a>

### SetUserSuspendedRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |
| suspended | [bool](#bool) |  |  |






<a name="buygo-v1-SetUserSuspendedResponse"></a>

### SetUserSuspendedResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [AdminUser](#buygo-v1-AdminUser) |  |  |






<a name="buygo-v1-Todo"></a>

### Todo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| kind | [TodoKind](#buygo-v1-TodoKind) |  |  |
| group_buy_id | [string](#string) |  | Exactly one is set. |
| event_id | [string](#string) |  |  |
| title | [string](#string) |  |  |
| amount | [int64](#int64) |  | Set for TODO_KIND_PAY_DIFFERENCE: what is still to pay and report, PaymentSummary.difference - pending_amount. |
| count | [int32](#int32) |  | Set for TODO_KIND_CONFIRM_PAYMENTS and TODO_KIND_REVIEW_PROPOSALS: how many payments or proposals wait. |






<a name="buygo-v1-TurnOffNotificationsRequest"></a>

### TurnOffNotificationsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| token | [string](#string) |  | The token of the unsubscribe link at the foot of a letter. |
| notification_class | [NotificationClass](#buygo-v1-NotificationClass) |  |  |






<a name="buygo-v1-TurnOffNotificationsResponse"></a>

### TurnOffNotificationsResponse







<a name="buygo-v1-UnlinkIdentityRequest"></a>

### UnlinkIdentityRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| provider | [LoginProvider](#buygo-v1-LoginProvider) |  |  |






<a name="buygo-v1-UnlinkIdentityResponse"></a>

### UnlinkIdentityResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  |  |






<a name="buygo-v1-UpdateAnnouncementRequest"></a>

### UpdateAnnouncementRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| title | [string](#string) |  |  |
| body | [string](#string) |  |  |
| pinned | [bool](#bool) |  |  |
| starts_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| ends_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="buygo-v1-UpdateAnnouncementResponse"></a>

### UpdateAnnouncementResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| announcement | [Announcement](#buygo-v1-Announcement) |  |  |






<a name="buygo-v1-UpdateMeRequest"></a>

### UpdateMeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| display_name | [string](#string) |  |  |
| default_contact | [Contact](#buygo-v1-Contact) |  | platform = CONTACT_PLATFORM_UNSPECIFIED (or unset) clears the default contact. |






<a name="buygo-v1-UpdateMeResponse"></a>

### UpdateMeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  |  |






<a name="buygo-v1-UpdateNotificationSettingsRequest"></a>

### UpdateNotificationSettingsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| notify_activity | [bool](#bool) | optional | A field left unset is left as it is: a page opened earlier must not switch back on what the link in a letter has since switched off. |
| notify_deadline | [bool](#bool) | optional |  |






<a name="buygo-v1-UpdateNotificationSettingsResponse"></a>

### UpdateNotificationSettingsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| me | [Me](#buygo-v1-Me) |  |  |






<a name="buygo-v1-UpdateUserRoleRequest"></a>

### UpdateUserRoleRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user_id | [string](#string) |  |  |
| role | [UserRole](#buygo-v1-UserRole) |  |  |






<a name="buygo-v1-UpdateUserRoleResponse"></a>

### UpdateUserRoleResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| user | [AdminUser](#buygo-v1-AdminUser) |  |  |





 


<a name="buygo-v1-DeletionBlockerKind"></a>

### DeletionBlockerKind


| Name | Number | Description |
| ---- | ------ | ----------- |
| DELETION_BLOCKER_KIND_UNSPECIFIED | 0 |  |
| DELETION_BLOCKER_KIND_SYSADMIN | 1 | The caller is a sysadmin; another sysadmin must change their role first. Carries no id. |
| DELETION_BLOCKER_KIND_ORDER_NOT_RECEIVED | 2 | An order of the caller still has items that are neither delivered nor failed. |
| DELETION_BLOCKER_KIND_ORDER_NOT_PAID | 3 | An order of the caller is not paid in full. |
| DELETION_BLOCKER_KIND_REGISTRATION_NOT_ENDED | 4 | The caller is registered for an event that has not ended. |
| DELETION_BLOCKER_KIND_GROUP_BUY_NOT_ARCHIVED | 5 | The caller created a group buy that is not archived. |
| DELETION_BLOCKER_KIND_EVENT_NOT_ARCHIVED | 6 | The caller created an event that is not archived. |
| DELETION_BLOCKER_KIND_BUNDLE_OWNER | 7 | The caller owns a bundle that is not ordered yet, in a group buy that is not archived. |



<a name="buygo-v1-LoginProvider"></a>

### LoginProvider


| Name | Number | Description |
| ---- | ------ | ----------- |
| LOGIN_PROVIDER_UNSPECIFIED | 0 |  |
| LOGIN_PROVIDER_DISCORD | 1 |  |
| LOGIN_PROVIDER_LINE | 2 |  |
| LOGIN_PROVIDER_GOOGLE | 3 |  |
| LOGIN_PROVIDER_DEV | 4 | Development fake login only. |



<a name="buygo-v1-ManagerInviteKind"></a>

### ManagerInviteKind
What an invite link is for.

| Name | Number | Description |
| ---- | ------ | ----------- |
| MANAGER_INVITE_KIND_UNSPECIFIED | 0 |  |
| MANAGER_INVITE_KIND_GROUP_BUY | 1 | The invite is for a group buy. |
| MANAGER_INVITE_KIND_EVENT | 2 | The invite is for an event. |



<a name="buygo-v1-NotificationClass"></a>

### NotificationClass
The two kinds of notification a person switches.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTIFICATION_CLASS_UNSPECIFIED | 0 |  |
| NOTIFICATION_CLASS_ACTIVITY | 1 |  |
| NOTIFICATION_CLASS_DEADLINE | 2 |  |



<a name="buygo-v1-TodoKind"></a>

### TodoKind


| Name | Number | Description |
| ---- | ------ | ----------- |
| TODO_KIND_UNSPECIFIED | 0 |  |
| TODO_KIND_CHOOSE_PICKUP | 1 |  |
| TODO_KIND_PAY_DIFFERENCE | 2 |  |
| TODO_KIND_FILL_STORE_SYSTEM | 3 |  |
| TODO_KIND_CONFIRM_PAYMENTS | 4 | Payments wait for someone who runs the group buy or the event. |
| TODO_KIND_REVIEW_PROPOSALS | 5 | Proposed products wait for review in a group buy the caller runs. |



<a name="buygo-v1-UserRole"></a>

### UserRole


| Name | Number | Description |
| ---- | ------ | ----------- |
| USER_ROLE_UNSPECIFIED | 0 |  |
| USER_ROLE_USER | 1 |  |
| USER_ROLE_ORGANIZER | 2 | May create new group buys and events. |
| USER_ROLE_SYSADMIN | 3 |  |


 

 


<a name="buygo-v1-UserService"></a>

### UserService
UserService covers the signed-in user&#39;s own account, the home page, site-wide
announcements and system administration of users.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetMe | [GetMeRequest](#buygo-v1-GetMeRequest) | [GetMeResponse](#buygo-v1-GetMeResponse) | GetMe returns the caller&#39;s profile, or an empty response for a guest. Access: Public |
| UpdateMe | [UpdateMeRequest](#buygo-v1-UpdateMeRequest) | [UpdateMeResponse](#buygo-v1-UpdateMeResponse) | UpdateMe changes the caller&#39;s display name and default contact. Access: Authenticated |
| RequestEmailConfirmation | [RequestEmailConfirmationRequest](#buygo-v1-RequestEmailConfirmationRequest) | [RequestEmailConfirmationResponse](#buygo-v1-RequestEmailConfirmationResponse) | Sends a confirmation letter to an address, which becomes the caller&#39;s once the link in it is used. Refused through an access token. Access: Authenticated |
| ConfirmEmail | [ConfirmEmailRequest](#buygo-v1-ConfirmEmailRequest) | [ConfirmEmailResponse](#buygo-v1-ConfirmEmailResponse) | Uses the link of a confirmation letter. Only the signed-in person who asked for it; refused through an access token. Access: Authenticated |
| UpdateNotificationSettings | [UpdateNotificationSettingsRequest](#buygo-v1-UpdateNotificationSettingsRequest) | [UpdateNotificationSettingsResponse](#buygo-v1-UpdateNotificationSettingsResponse) | Switches the caller&#39;s notification settings; only the fields set in the request change. Refused through an access token. Access: Authenticated |
| TurnOffNotifications | [TurnOffNotificationsRequest](#buygo-v1-TurnOffNotificationsRequest) | [TurnOffNotificationsResponse](#buygo-v1-TurnOffNotificationsResponse) | Switches one kind of notification off from the link in a letter, without signing in. Access: Public |
| GetMyDeletionBlockers | [GetMyDeletionBlockersRequest](#buygo-v1-GetMyDeletionBlockersRequest) | [GetMyDeletionBlockersResponse](#buygo-v1-GetMyDeletionBlockersResponse) | GetMyDeletionBlockers lists everything that keeps the caller from deleting themselves. Empty means DeleteMe would go through. Access: Authenticated |
| DeleteMe | [DeleteMeRequest](#buygo-v1-DeleteMeRequest) | [DeleteMeResponse](#buygo-v1-DeleteMeResponse) | DeleteMe deletes the caller for good, without a grace period. Their personal data, login methods, sessions and access tokens are removed; their orders, registrations, group buys and events stay, under a user without a name. FailedPrecondition with reason DELETION_BLOCKED while GetMyDeletionBlockers lists anything. Not callable with an access token. Access: Authenticated |
| UnlinkIdentity | [UnlinkIdentityRequest](#buygo-v1-UnlinkIdentityRequest) | [UnlinkIdentityResponse](#buygo-v1-UnlinkIdentityResponse) | UnlinkIdentity removes one login method. The last one cannot be removed. Not callable with an access token. Access: Authenticated |
| CreateAccessToken | [CreateAccessTokenRequest](#buygo-v1-CreateAccessTokenRequest) | [CreateAccessTokenResponse](#buygo-v1-CreateAccessTokenResponse) | CreateAccessToken creates a token for AI agents. The plaintext is returned only here. Not callable with an access token. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| ListAccessTokens | [ListAccessTokensRequest](#buygo-v1-ListAccessTokensRequest) | [ListAccessTokensResponse](#buygo-v1-ListAccessTokensResponse) | ListAccessTokens lists the caller&#39;s tokens without plaintext. Access: Authenticated |
| RevokeAccessToken | [RevokeAccessTokenRequest](#buygo-v1-RevokeAccessTokenRequest) | [RevokeAccessTokenResponse](#buygo-v1-RevokeAccessTokenResponse) | RevokeAccessToken revokes one of the caller&#39;s tokens. Access: Authenticated |
| GetManagerInvite | [GetManagerInviteRequest](#buygo-v1-GetManagerInviteRequest) | [GetManagerInviteResponse](#buygo-v1-GetManagerInviteResponse) | GetManagerInvite shows what an invite link is for, so the invitee can decide before accepting. An unknown, used, revoked or expired token (or an empty one) all answer the same NotFound, so the answer never tells which. It does not use the invite up. Access: Authenticated |
| AcceptManagerInvite | [AcceptManagerInviteRequest](#buygo-v1-AcceptManagerInviteRequest) | [AcceptManagerInviteResponse](#buygo-v1-AcceptManagerInviteResponse) | AcceptManagerInvite makes the caller a manager of the group buy or event the invite is for. An invite works once. A caller who already manages it gets the id back without using it up. Not callable with an access token. Access: Authenticated |
| ListFavoriteManagers | [ListFavoriteManagersRequest](#buygo-v1-ListFavoriteManagersRequest) | [ListFavoriteManagersResponse](#buygo-v1-ListFavoriteManagersResponse) | ListFavoriteManagers lists the caller&#39;s favourite managers, shared by group buys and events. Access: Authenticated |
| AddFavoriteManager | [AddFavoriteManagerRequest](#buygo-v1-AddFavoriteManagerRequest) | [AddFavoriteManagerResponse](#buygo-v1-AddFavoriteManagerResponse) | AddFavoriteManager puts a user on the caller&#39;s list. The user must currently be a manager of a group buy or event the caller created. At most 50. Adding twice is not an error. Access: Authenticated |
| RemoveFavoriteManager | [RemoveFavoriteManagerRequest](#buygo-v1-RemoveFavoriteManagerRequest) | [RemoveFavoriteManagerResponse](#buygo-v1-RemoveFavoriteManagerResponse) | RemoveFavoriteManager takes a user off the caller&#39;s list. It does not change where that user already is a manager. Access: Authenticated |
| ListFavoriteVips | [ListFavoriteVipsRequest](#buygo-v1-ListFavoriteVipsRequest) | [ListFavoriteVipsResponse](#buygo-v1-ListFavoriteVipsResponse) | ListFavoriteVips lists the caller&#39;s favourite VIPs (rule VP-10). Only for callers who manage something. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| AddFavoriteVip | [AddFavoriteVipRequest](#buygo-v1-AddFavoriteVipRequest) | [AddFavoriteVipResponse](#buygo-v1-AddFavoriteVipResponse) | AddFavoriteVip puts a user on the caller&#39;s favourite-VIP list; not oneself. At most 50. Adding twice is not an error. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| RemoveFavoriteVip | [RemoveFavoriteVipRequest](#buygo-v1-RemoveFavoriteVipRequest) | [RemoveFavoriteVipResponse](#buygo-v1-RemoveFavoriteVipResponse) | RemoveFavoriteVip takes a user off the caller&#39;s favourite-VIP list. It does not change any group buy&#39;s VIP list. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| LookupUser | [LookupUserRequest](#buygo-v1-LookupUserRequest) | [LookupUserResponse](#buygo-v1-LookupUserResponse) | LookupUser returns the display name and avatar of the user with exactly this id, so a manager can confirm who they are about to create an order for or transfer to. There is no search by name. Suspended users are returned like anyone else. Access: Authenticated (organizer, sysadmin, or creator/manager of anything) |
| GetHomeFeatured | [GetHomeFeaturedRequest](#buygo-v1-GetHomeFeaturedRequest) | [GetHomeFeaturedResponse](#buygo-v1-GetHomeFeaturedResponse) | GetHomeFeatured returns the one item to feature on the home page, if any. Access: Public |
| GetMyTodos | [GetMyTodosRequest](#buygo-v1-GetMyTodosRequest) | [GetMyTodosResponse](#buygo-v1-GetMyTodosResponse) | GetMyTodos returns things the caller must act on across their orders and registrations. Access: Authenticated |
| ListAnnouncements | [ListAnnouncementsRequest](#buygo-v1-ListAnnouncementsRequest) | [ListAnnouncementsResponse](#buygo-v1-ListAnnouncementsResponse) | ListAnnouncements returns announcements. Guests and members get only active ones. Access: Public |
| CreateAnnouncement | [CreateAnnouncementRequest](#buygo-v1-CreateAnnouncementRequest) | [CreateAnnouncementResponse](#buygo-v1-CreateAnnouncementResponse) | CreateAnnouncement publishes a site-wide announcement. Access: Admin only |
| UpdateAnnouncement | [UpdateAnnouncementRequest](#buygo-v1-UpdateAnnouncementRequest) | [UpdateAnnouncementResponse](#buygo-v1-UpdateAnnouncementResponse) | UpdateAnnouncement edits an announcement. Access: Admin only |
| DeleteAnnouncement | [DeleteAnnouncementRequest](#buygo-v1-DeleteAnnouncementRequest) | [DeleteAnnouncementResponse](#buygo-v1-DeleteAnnouncementResponse) | DeleteAnnouncement removes an announcement. Access: Admin only |
| ListUsers | [ListUsersRequest](#buygo-v1-ListUsersRequest) | [ListUsersResponse](#buygo-v1-ListUsersResponse) | ListUsers lists and searches all users. Access: Admin only |
| UpdateUserRole | [UpdateUserRoleRequest](#buygo-v1-UpdateUserRoleRequest) | [UpdateUserRoleResponse](#buygo-v1-UpdateUserRoleResponse) | UpdateUserRole grants or removes the organizer or sysadmin role. Callers cannot change their own role. Access: Admin only |
| SetUserSuspended | [SetUserSuspendedRequest](#buygo-v1-SetUserSuspendedRequest) | [SetUserSuspendedResponse](#buygo-v1-SetUserSuspendedResponse) | SetUserSuspended suspends or restores a user. Suspending deletes all their sessions. Callers cannot suspend themselves. Access: Admin only |

 



## Scalar Value Types

| .proto Type | Notes | C++ | Java | Python | Go | C# | PHP | Ruby |
| ----------- | ----- | --- | ---- | ------ | -- | -- | --- | ---- |
| <a name="double" /> double |  | double | double | float | float64 | double | float | Float |
| <a name="float" /> float |  | float | float | float | float32 | float | float | Float |
| <a name="int32" /> int32 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint32 instead. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="int64" /> int64 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint64 instead. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="uint32" /> uint32 | Uses variable-length encoding. | uint32 | int | int/long | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="uint64" /> uint64 | Uses variable-length encoding. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum or Fixnum (as required) |
| <a name="sint32" /> sint32 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int32s. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sint64" /> sint64 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int64s. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="fixed32" /> fixed32 | Always four bytes. More efficient than uint32 if values are often greater than 2^28. | uint32 | int | int | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="fixed64" /> fixed64 | Always eight bytes. More efficient than uint64 if values are often greater than 2^56. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum |
| <a name="sfixed32" /> sfixed32 | Always four bytes. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sfixed64" /> sfixed64 | Always eight bytes. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="bool" /> bool |  | bool | boolean | boolean | bool | bool | boolean | TrueClass/FalseClass |
| <a name="string" /> string | A string must always contain UTF-8 encoded or 7-bit ASCII text. | string | String | str/unicode | string | string | string | String (UTF-8) |
| <a name="bytes" /> bytes | May contain any arbitrary sequence of bytes. | string | ByteString | str | []byte | ByteString | string | String (ASCII-8BIT) |

