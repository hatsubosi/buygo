package groupbuy

import "github.com/hatsubosi/buygo/api/internal/domain/payment"

// PaymentMethods are the payment methods g accepts; the payment record
// rules themselves are shared with events (payment package, A-6b).
func (g *GroupBuy) PaymentMethods() payment.Methods {
	return payment.Methods{Cash: g.CashEnabled, Transfer: g.TransferEnabled}
}
