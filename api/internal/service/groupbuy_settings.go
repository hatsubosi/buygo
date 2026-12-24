package service

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

// GroupBuySettingsInput is the settings part of CreateGroupBuy and
// UpdateGroupBuy as the client sent it; parseSettings checks it.
type GroupBuySettingsInput struct {
	Title               string
	Description         string
	CoverImageKey       string
	Deadline            *time.Time
	SourceCurrency      string
	ExchangeRate        string // decimal string (A-2)
	ActualExchangeRate  string // decimal string; empty: unknown
	Rounding            *groupbuy.RoundingConfig
	PricingMode         groupbuy.PricingMode
	NoticeText          string
	ExpectedArrivalText string
	PickupTiming        groupbuy.PickupTiming
	PaymentTiming       groupbuy.PaymentTiming
	Payment             *PaymentSettingsInput // nil: not sent
	PickupOptions       []PickupOptionInput
	// Organizer contacts (GB-23); none sent means none.
	OrganizerContacts   []organizer.Contact
	OrganizerVisibility organizer.Visibility
	// Who can see it (GB-25); unspecified means everyone.
	Visibility visibility.Visibility
	// PX-01; nil: not sent, so an update leaves it as it is.
	Proxy *ProxySettingsInput
}

// ProxySettingsInput is GroupBuySettings.proxy as sent.
type ProxySettingsInput struct {
	ProposalsOpen bool
	PendingLimit  int // 0: the default
	FeeKind       groupbuy.ProxyFeeKind
	FeeAmount     int64  // fixed only
	FeePercent    string // percent only
}

type PaymentSettingsInput struct {
	CashEnabled          bool
	TransferEnabled      bool
	TransferInstructions string
}

type PickupOptionInput struct {
	Type        groupbuy.PickupType
	Fee         int64
	InfoMode    groupbuy.PickupInfoMode
	ExternalURL string
	Note        string
}

// Text limits in characters (OR-18), the same as the table's CHECKs.
const (
	maxTitleRunes           = 100
	maxDescriptionRunes     = 5000
	maxNoticeRunes          = 5000
	maxExpectedArrivalRunes = 200
	maxTransferRunes        = 1000
	maxPickupNoteRunes      = 30
	maxURLRunes             = 2000
	maxRoundingDigit        = 4
)

// How many of one member's proposals may wait for review (PX-01).
const (
	defaultPendingLimit = 20
	maxPendingLimit     = 50
)

// groupBuySettings is a checked GroupBuySettingsInput.
type groupBuySettings struct {
	title, description, coverImageKey string
	deadline                          *time.Time
	sourceCurrency                    string
	exchangeRate                      decimal.Decimal
	actualExchangeRate                *decimal.Decimal
	rounding                          groupbuy.RoundingConfig
	pricingMode                       groupbuy.PricingMode
	noticeText, expectedArrivalText   string
	pickupTiming                      groupbuy.PickupTiming
	paymentTiming                     groupbuy.PaymentTiming
	cashEnabled, transferEnabled      bool
	transferInstructions              string
	pickupOptions                     []*groupbuy.PickupOption
	organizerContacts                 organizer.Contacts
	visibility                        visibility.Visibility
	proxy                             *ProxySettingsInput // checked; nil: not sent
	proxyFee                          groupbuy.ProxyFee   // of proxy
}

// parseSettings checks the input. On create, enum settings left
// UNSPECIFIED take the table defaults, as does a missing payment section;
// update replaces everything, so an UNSPECIFIED enum is InvalidArgument and
// a missing payment section means both methods off.
func parseSettings(in GroupBuySettingsInput, create bool) (*groupBuySettings, error) {
	s := &groupBuySettings{
		title:               in.Title,
		description:         in.Description,
		coverImageKey:       in.CoverImageKey,
		deadline:            in.Deadline,
		sourceCurrency:      in.SourceCurrency,
		noticeText:          in.NoticeText,
		expectedArrivalText: in.ExpectedArrivalText,
	}
	if strings.TrimSpace(in.Title) == "" || utf8.RuneCountInString(in.Title) > maxTitleRunes {
		return nil, invalid("title 必填，最多 %d 字", maxTitleRunes)
	}
	for _, f := range []struct {
		name, value string
		max         int
	}{
		{"description", in.Description, maxDescriptionRunes},
		{"notice_text", in.NoticeText, maxNoticeRunes},
		{"expected_arrival_text", in.ExpectedArrivalText, maxExpectedArrivalRunes},
	} {
		if utf8.RuneCountInString(f.value) > f.max {
			return nil, invalid("%s 最多 %d 字", f.name, f.max)
		}
	}

	if err := money.CheckCurrency("source_currency", in.SourceCurrency); err != nil {
		return nil, err
	}
	var err error
	if s.exchangeRate, err = money.ParseRate("exchange_rate", in.ExchangeRate); err != nil {
		return nil, err
	}
	if s.actualExchangeRate, err = money.ParseOptionalRate("actual_exchange_rate", in.ActualExchangeRate); err != nil {
		return nil, err
	}

	switch {
	case in.Rounding == nil || in.Rounding.Method == groupbuy.RoundingMethodUnspecified:
		if !create {
			return nil, invalid("rounding.method 必填")
		}
		s.rounding = groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil}
		if in.Rounding != nil {
			s.rounding.Digit = in.Rounding.Digit
		}
	case in.Rounding.Method < groupbuy.RoundingMethodFloor || in.Rounding.Method > groupbuy.RoundingMethodRound:
		return nil, invalid("rounding.method 不合法")
	default:
		s.rounding = *in.Rounding
	}
	if s.rounding.Digit < 0 || s.rounding.Digit > maxRoundingDigit {
		return nil, invalid("rounding.digit 必須是 0 到 %d", maxRoundingDigit)
	}

	if s.pricingMode, err = enumSetting("pricing_mode", in.PricingMode, groupbuy.PricingModePerItem, groupbuy.PricingModeWholeOrder, create); err != nil {
		return nil, err
	}
	if s.pickupTiming, err = enumSetting("pickup_timing", in.PickupTiming, groupbuy.PickupTimingAtOrder, groupbuy.PickupTimingAtArrival, create); err != nil {
		return nil, err
	}
	if s.paymentTiming, err = enumSetting("payment_timing", in.PaymentTiming, groupbuy.PaymentTimingAtOrder, groupbuy.PaymentTimingAtDelivery, create); err != nil {
		return nil, err
	}

	switch {
	case in.Payment != nil:
		s.cashEnabled, s.transferEnabled = in.Payment.CashEnabled, in.Payment.TransferEnabled
		s.transferInstructions = in.Payment.TransferInstructions
	case create:
		s.cashEnabled = true // the table default
	}
	if utf8.RuneCountInString(s.transferInstructions) > maxTransferRunes {
		return nil, invalid("payment.transfer_instructions 最多 %d 字", maxTransferRunes)
	}

	seen := map[groupbuy.PickupType]bool{}
	for _, o := range in.PickupOptions {
		if o.Type < groupbuy.PickupTypeSelf || o.Type > groupbuy.PickupTypeStore {
			return nil, invalid("pickup_options.type 不合法")
		}
		if seen[o.Type] {
			return nil, invalid("每種取貨方式只能有一筆")
		}
		seen[o.Type] = true
		if o.Fee < 0 {
			return nil, invalid("pickup_options.fee 不能是負數")
		}
		if err := money.CheckAmount("pickup_options.fee ", o.Fee); err != nil {
			return nil, err
		}
		mode := o.InfoMode
		switch mode {
		case groupbuy.PickupInfoModeUnspecified:
			mode = groupbuy.PickupInfoModeCollect
		case groupbuy.PickupInfoModeCollect:
		case groupbuy.PickupInfoModeExternalLink:
			if o.Type != groupbuy.PickupTypeStore {
				return nil, invalid("只有店到店可以用外部連結收件")
			}
		default:
			return nil, invalid("pickup_options.info_mode 不合法")
		}
		if o.ExternalURL != "" {
			if err := checkURL("pickup_options.external_url", o.ExternalURL); err != nil {
				return nil, err
			}
		}
		// PK-08: trimmed; empty means none; at most 30 characters.
		note := strings.TrimSpace(o.Note)
		if utf8.RuneCountInString(note) > maxPickupNoteRunes {
			return nil, invalid("取貨方式的備註最多 %d 字", maxPickupNoteRunes)
		}
		s.pickupOptions = append(s.pickupOptions, &groupbuy.PickupOption{
			Type: o.Type, Fee: o.Fee, InfoMode: mode, ExternalURL: o.ExternalURL, Note: note,
		})
	}
	if s.organizerContacts, err = organizer.Parse(in.OrganizerContacts, in.OrganizerVisibility); err != nil {
		return nil, err
	}
	if s.visibility, err = visibility.Parse(in.Visibility); err != nil {
		return nil, err
	}
	if in.Proxy != nil {
		proxy := *in.Proxy
		if proxy.PendingLimit == 0 {
			proxy.PendingLimit = defaultPendingLimit
		}
		if proxy.PendingLimit < 1 || proxy.PendingLimit > maxPendingLimit {
			return nil, invalid("proxy.pending_limit 必須是 1 到 %d", maxPendingLimit)
		}
		s.proxy = &proxy
		if s.proxyFee, err = parseProxyFee(proxy); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// parseProxyFee checks the fee setting (PX-24): the kind with exactly its own
// field, nothing rounded. An unspecified kind is none.
func parseProxyFee(in ProxySettingsInput) (groupbuy.ProxyFee, error) {
	none := groupbuy.ProxyFee{}
	switch in.FeeKind {
	case groupbuy.ProxyFeeKindNone, groupbuy.ProxyFeeKindFixed, groupbuy.ProxyFeeKindPercent:
	default:
		return none, invalid("proxy.fee_kind 不合法")
	}
	if in.FeeKind != groupbuy.ProxyFeeKindFixed && in.FeeAmount != 0 {
		return none, invalid("proxy.fee_amount 只有固定代購費能填")
	}
	if in.FeeKind != groupbuy.ProxyFeeKindPercent && in.FeePercent != "" {
		return none, invalid("proxy.fee_percent 只有百分比代購費能填")
	}
	switch in.FeeKind {
	case groupbuy.ProxyFeeKindFixed:
		if in.FeeAmount < 1 || in.FeeAmount > money.MaxAmount {
			return none, invalid("proxy.fee_amount 必須是 1 到 1,000,000,000")
		}
		return groupbuy.ProxyFee{Kind: in.FeeKind, Amount: in.FeeAmount}, nil
	case groupbuy.ProxyFeeKindPercent:
		percent, err := money.ParseDecimal("proxy.fee_percent", in.FeePercent, 2, 3)
		if err != nil {
			return none, err
		}
		if !percent.IsPositive() || percent.GreaterThan(decimal.NewFromInt(100)) {
			return none, invalid("proxy.fee_percent 必須大於 0、不超過 100")
		}
		return groupbuy.ProxyFee{Kind: in.FeeKind, Percent: percent}, nil
	}
	return none, nil
}

// enumSetting checks one enum setting: UNSPECIFIED takes def on create and
// is rejected on update; values outside [def, last] are rejected.
func enumSetting[T ~int](field string, v, def, last T, create bool) (T, error) {
	if v == 0 {
		if create {
			return def, nil
		}
		return 0, invalid("%s 必填", field)
	}
	if v < def || v > last {
		return 0, invalid("%s 不合法", field)
	}
	return v, nil
}

func (s *groupBuySettings) hasPickup(t groupbuy.PickupType) bool {
	for _, o := range s.pickupOptions {
		if o.Type == t {
			return true
		}
	}
	return false
}

// applyTo writes the settings onto gb. A pickup option keeps the ID of the
// existing option of its type, so orders that chose it keep pointing at it.
func (s *groupBuySettings) applyTo(gb *groupbuy.GroupBuy, existing []*groupbuy.PickupOption) {
	gb.Title = s.title
	gb.Description = s.description
	gb.CoverImageKey = s.coverImageKey
	gb.Deadline = s.deadline
	gb.SourceCurrency = s.sourceCurrency
	gb.ExchangeRate = s.exchangeRate
	gb.ActualExchangeRate = s.actualExchangeRate
	rounding := s.rounding
	gb.Rounding = &rounding
	gb.PricingMode = s.pricingMode
	gb.NoticeText = s.noticeText
	gb.ExpectedArrivalText = s.expectedArrivalText
	gb.PickupTiming = s.pickupTiming
	gb.PaymentTiming = s.paymentTiming
	gb.CashEnabled = s.cashEnabled
	gb.TransferEnabled = s.transferEnabled
	gb.TransferInstructions = s.transferInstructions
	gb.OrganizerContacts = s.organizerContacts
	gb.Visibility = s.visibility
	// PX-01: not sent, the group buy keeps what it has; a new one has nothing.
	if s.proxy != nil {
		gb.ProposalsOpen, gb.ProposalPendingLimit = s.proxy.ProposalsOpen, s.proxy.PendingLimit
		gb.ProxyFee = s.proxyFee
	} else if gb.ProposalPendingLimit == 0 {
		gb.ProposalPendingLimit = defaultPendingLimit
	}

	ids := map[groupbuy.PickupType]string{}
	for _, o := range existing {
		ids[o.Type] = o.ID
	}
	gb.PickupOptions = nil
	for _, o := range s.pickupOptions {
		opt := *o
		opt.ID = ids[o.Type]
		if opt.ID == "" {
			opt.ID = uuid.New().String()
		}
		gb.PickupOptions = append(gb.PickupOptions, &opt)
	}
}

// checkURL applies UR-01: https only, a host name, at most 2,000 characters.
func checkURL(field, s string) error {
	if utf8.RuneCountInString(s) > maxURLRunes {
		return invalid("%s 最多 %d 字", field, maxURLRunes)
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return invalid("%s 必須是 https:// 開頭的網址", field)
	}
	return nil
}
