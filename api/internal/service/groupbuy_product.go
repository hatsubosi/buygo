package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

// Text limits of products and specs, counted in characters (the columns'
// CHECKs, OR-18).
const (
	maxProductNameRunes        = 100
	maxProductDescriptionRunes = 5000
	maxSpecNameRunes           = 50
)

// ProductInput is a product as AddProduct and UpdateProduct receive it.
// Prices and the rate are decimal strings (A-2); an empty ExchangeRate and a
// nil Rounding (or one with no method) mean "use the group buy's".
type ProductInput struct {
	Name             string
	Description      string
	ImageKey         string
	ExternalImageURL string
	PriceOriginal    string
	ExchangeRate     string
	Rounding         *groupbuy.RoundingConfig
	SourceURL        string
	Specs            []SpecInput
	Bundle           *BundleInput // set for a bundle product (BD-01)
}

// BundleInput is the bundle settings of a ProductInput.
type BundleInput struct {
	Opening    groupbuy.BundleOpening
	MaxBundles int
}

// SpecInput is one spec of a ProductInput. ID is empty for a new spec; the
// spec with the empty name is the default spec (A-1e).
type SpecInput struct {
	ID               string
	Name             string
	MaxQuantity      *int
	PerPersonLimit   *int
	ImageKey         string
	ExternalImageURL string
	SourceURL        string
	PriceOriginal    string // empty: the product's price (PR-13)
	BundleQuantity   *int   // a bundle product's piece only (BD-01)
}

// ProductFieldError is one problem in a ProductInput. SpecIndex is the
// spec's position in the request, -1 when the problem is the product's own;
// Field is the proto field name, without the index (A-16).
type ProductFieldError struct {
	SpecIndex int
	Field     string
	Message   string
}

// checkProduct checks a product input against the group buy it goes into and
// collects every problem instead of stopping at the first (BatchAddProducts
// reports them all, A-16). old is the stored product on update, nil on add:
// an image key that did not change is not checked again (A-16b). The specs
// of the result carry the IDs of the input, unchecked.
func checkProduct(in ProductInput, mode groupbuy.PricingMode, imgs *imageCheck, old *groupbuy.Product) (*groupbuy.Product, []ProductFieldError) {
	var errs []ProductFieldError
	add := func(spec int, field string, err error) {
		msg := strings.TrimPrefix(err.Error(), ErrInvalidArgument.Error()+": ")
		errs = append(errs, ProductFieldError{SpecIndex: spec, Field: field, Message: msg})
	}
	addf := func(spec int, field, format string, args ...any) {
		add(spec, field, fmt.Errorf(format, args...))
	}

	p := &groupbuy.Product{
		Name:             in.Name,
		Description:      in.Description,
		ImageKey:         in.ImageKey,
		ExternalImageURL: in.ExternalImageURL,
		SourceURL:        in.SourceURL,
	}
	bundle := in.Bundle != nil
	// GLOSSARY: a bundle product's specs are its 子項目.
	word := "規格"
	if bundle {
		word = "子項目"
	}
	if bundle {
		p.BundleOpening, p.BundleMax = in.Bundle.Opening, in.Bundle.MaxBundles
		if p.BundleOpening != groupbuy.BundleOpeningManagers && p.BundleOpening != groupbuy.BundleOpeningMembers {
			addf(-1, "bundle.opening", "bundle.opening 要選誰可以開套組")
		}
		if p.BundleMax < 1 || p.BundleMax > groupbuy.MaxBundles {
			addf(-1, "bundle.max_bundles", "bundle.max_bundles 必須是 1 到 %d", groupbuy.MaxBundles)
		}
		if len(in.Specs) < 1 || len(in.Specs) > groupbuy.MaxBundlePieces {
			addf(-1, "specs", "套組要有 1 到 %d 個子項目", groupbuy.MaxBundlePieces)
		}
	}
	// addsUp: the pieces' prices and counts are all usable, so their total
	// can be compared with the price (BD-02).
	addsUp := bundle && len(in.Specs) > 0
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > maxProductNameRunes {
		addf(-1, "name", "name 必填，最多 %d 字", maxProductNameRunes)
	}
	if utf8.RuneCountInString(in.Description) > maxProductDescriptionRunes {
		addf(-1, "description", "description 最多 %d 字", maxProductDescriptionRunes)
	}
	var err error
	if in.PriceOriginal == "" {
		// The parser's sentence is about digits; an empty price gets "required", like the name.
		addf(-1, "price_original", "price_original 必填")
		addsUp = false
	} else if p.PriceOriginal, err = money.ParsePrice("price_original", in.PriceOriginal); err != nil {
		add(-1, "price_original", err)
		addsUp = false
	}
	if p.ExchangeRate, err = money.ParseOptionalRate("exchange_rate", in.ExchangeRate); err != nil {
		add(-1, "exchange_rate", err)
	}
	if r := in.Rounding; r != nil && r.Method != groupbuy.RoundingMethodUnspecified {
		switch {
		case r.Method < groupbuy.RoundingMethodFloor || r.Method > groupbuy.RoundingMethodRound:
			addf(-1, "rounding", "rounding.method 不是可用的進位方式")
		case r.Digit < 0 || r.Digit > maxRoundingDigit:
			addf(-1, "rounding", "rounding.digit 必須是 0 到 %d", maxRoundingDigit)
		default:
			p.Rounding = &groupbuy.RoundingConfig{Method: r.Method, Digit: r.Digit}
		}
	}
	// PR-11: whole-order pricing converts the order total, so a product
	// has no rate or rounding of its own.
	if mode == groupbuy.PricingModeWholeOrder {
		if in.ExchangeRate != "" {
			addf(-1, "exchange_rate", "整單結算的團購，商品不能有自己的匯率")
		}
		if in.Rounding != nil && in.Rounding.Method != groupbuy.RoundingMethodUnspecified {
			addf(-1, "rounding", "整單結算的團購，商品不能有自己的進位")
		}
	}
	oldKey := ""
	if old != nil {
		oldKey = old.ImageKey
	}
	if err := imgs.check("image_key", image.PurposeProduct, in.ImageKey, oldKey); err != nil {
		add(-1, "image_key", err)
	}
	for _, f := range [][2]string{{"external_image_url", in.ExternalImageURL}, {"source_url", in.SourceURL}} {
		if f[1] == "" {
			continue
		}
		if err := checkURL(f[0], f[1]); err != nil {
			add(-1, f[0], err)
		}
	}

	// A-1e: names are compared trimmed; with more than one spec every spec
	// needs a name, and no two the same.
	seenName := map[string]bool{}
	seenID := map[string]bool{}
	for i, sin := range in.Specs {
		sp := &groupbuy.ProductSpec{
			ID:               sin.ID,
			Name:             strings.TrimSpace(sin.Name),
			MaxQuantity:      sin.MaxQuantity,
			PerPersonLimit:   sin.PerPersonLimit,
			ImageKey:         sin.ImageKey,
			ExternalImageURL: sin.ExternalImageURL,
			SourceURL:        sin.SourceURL,
			SortOrder:        i,
			BundleQuantity:   sin.BundleQuantity,
		}
		sp.IsDefault = sp.Name == ""
		if sp.PriceOriginal, err = money.ParseOptionalPrice("price_original", sin.PriceOriginal); err != nil {
			add(i, "price_original", err)
		} else if !bundle && sp.IsDefault && sp.PriceOriginal != nil {
			addf(i, "price_original", "沒有變體的商品不能另設規格價格，請改商品的價格")
		}
		switch {
		case !bundle && sin.BundleQuantity != nil:
			addf(i, "bundle_quantity", "bundle_quantity 只有套組的子項目可以設")
		case bundle:
			if sp.PriceOriginal == nil {
				addf(i, "price_original", "子項目要有自己的原始價格")
				addsUp = false
			}
			if n := sin.BundleQuantity; n == nil || *n < 1 || *n > groupbuy.MaxBundleQuantity {
				addf(i, "bundle_quantity", "bundle_quantity（每套幾個）必須是 1 到 %d", groupbuy.MaxBundleQuantity)
				addsUp = false
			}
			if sin.MaxQuantity != nil {
				addf(i, "max_quantity", "子項目不能設數量上限，名額由套數決定")
			}
		}
		switch {
		case sp.Name == "" && bundle:
			addf(i, "name", "子項目都要有名稱")
		case sp.Name == "" && len(in.Specs) > 1:
			addf(i, "name", "有多個規格時每個都要有名稱")
		case utf8.RuneCountInString(sp.Name) > maxSpecNameRunes:
			addf(i, "name", "%s名稱最多 %d 字", word, maxSpecNameRunes)
		case seenName[sp.Name]:
			addf(i, "name", "%s名稱「%s」重複", word, sp.Name)
		}
		seenName[sp.Name] = true
		if sin.ID != "" {
			if seenID[sin.ID] {
				addf(i, "id", "同一個%s送了兩次", word)
			}
			seenID[sin.ID] = true
		}
		if sin.MaxQuantity != nil && *sin.MaxQuantity < 0 {
			addf(i, "max_quantity", "數量上限不能小於 0")
		}
		if sin.PerPersonLimit != nil && *sin.PerPersonLimit <= 0 {
			addf(i, "per_person_limit", "每人限購必須大於 0")
		}
		oldSpecKey := ""
		if old != nil {
			for _, o := range old.Specs {
				if o.ID == sin.ID {
					oldSpecKey = o.ImageKey
				}
			}
		}
		if err := imgs.check("specs.image_key", image.PurposeSpec, sin.ImageKey, oldSpecKey); err != nil {
			add(i, "image_key", err)
		}
		for _, f := range [][2]string{{"external_image_url", sin.ExternalImageURL}, {"source_url", sin.SourceURL}} {
			if f[1] == "" {
				continue
			}
			if err := checkURL("specs."+f[0], f[1]); err != nil {
				add(i, f[0], err)
			}
		}
		p.Specs = append(p.Specs, sp)
	}
	if addsUp {
		if total := groupbuy.PiecesTotal(p.Specs); !total.Equal(p.PriceOriginal) {
			addf(-1, "price_original", "子項目的價格合計是 %s，一套的價格是 %s，差 %s",
				total, p.PriceOriginal, total.Sub(p.PriceOriginal).Abs())
		}
	}
	return p, errs
}

// MaxBatchProducts is how many products one BatchAddProducts may carry.
const MaxBatchProducts = 100

// BatchItemError is one problem of one item of a batch (A-16). SpecIndex is
// -1 when the problem is the product's own.
type BatchItemError struct {
	ProductIndex int
	SpecIndex    int
	Field        string
	Message      string
}

// BatchAddResult is what BatchAddProducts did: with errors nothing is
// written and Products is empty; a dry run returns the products it would
// create; Written says whether they were stored.
type BatchAddResult struct {
	Products []*groupbuy.Product
	Errors   []BatchItemError
	Written  bool
}

// firstInvalid turns the first problem into an InvalidArgument error, naming
// the spec it is in.
func firstInvalid(errs []ProductFieldError) error {
	e := errs[0]
	if e.SpecIndex >= 0 {
		return invalid("specs[%d]：%s", e.SpecIndex, e.Message)
	}
	return invalid("%s", e.Message)
}

// checkProductWrite is who may change a group buy's products, and when:
// creator, managers and sysadmins (GB-09); never while archived (A-1).
func checkProductWrite(c caller, gb *groupbuy.GroupBuy) error {
	if !c.visible(gb) {
		return ErrNotFound
	}
	if !c.canManage(gb) {
		return ErrPermissionDenied
	}
	if gb.Status == groupbuy.GroupBuyStatusArchived {
		return failed("團購已封存，請先還原成已截止")
	}
	return nil
}

// checkOneProductWrite is checkProductWrite for a write naming a product.
// Another member's proposed product answers like one that does not exist
// (PX-21); its proposer may see it and is refused as for any product.
func checkOneProductWrite(c caller, gb *groupbuy.GroupBuy, p *groupbuy.Product) error {
	if p.ProposedBy != "" && p.ProposedBy != c.id && !c.canManage(gb) {
		return ErrNotFound
	}
	return checkProductWrite(c, gb)
}

// AddProduct adds a product after the group buy's other products (PR-01):
// no specs give one default spec without limits; a single spec with an
// empty name is the default spec with its limits.
func (s *GroupBuyService) AddProduct(ctx context.Context, groupBuyID string, in ProductInput) (*groupbuy.Product, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	imgs, err := s.checkImages(ctx, userID, role, productImageKeys(in))
	if err != nil {
		return nil, err
	}
	return s.repo.CreateProduct(ctx, groupBuyID, func(gb *groupbuy.GroupBuy) (*groupbuy.Product, error) {
		if err := checkProductWrite(c, gb); err != nil {
			return nil, err
		}
		p, errs := checkProduct(in, gb.PricingMode, imgs, nil)
		if len(errs) > 0 {
			return nil, firstInvalid(errs)
		}
		for _, sp := range p.Specs {
			// A spec ID names a spec of this product, and a new product
			// has none (AZ-01).
			if sp.ID != "" {
				return nil, ErrNotFound
			}
		}
		np := newProduct(gb, p)
		if errs := priceLimitErrors(np); len(errs) > 0 {
			return nil, firstInvalid(errs)
		}
		return np, nil
	})
}

// priceLimitErrors reports a converted price, the VIP price included (VP-02),
// beyond money.MaxAmount: the product's, and each spec's that has its own
// original price (a spec without one carries the product's), and for a bundle
// product the price of one bundle (BD-07). p.Specs are in request order.
func priceLimitErrors(p *groupbuy.Product) []ProductFieldError {
	var errs []ProductFieldError
	check := func(spec int, normal int64, vip *int64) {
		err := money.CheckAmount("換算後的價格", normal)
		if err == nil && vip != nil {
			err = money.CheckAmount("換算後的 VIP 價", *vip)
		}
		if err != nil {
			errs = append(errs, ProductFieldError{SpecIndex: spec, Field: "price_original",
				Message: strings.TrimPrefix(err.Error(), ErrInvalidArgument.Error()+": ")})
		}
	}
	check(-1, p.PriceFinal, p.VIPPriceFinal)
	if p.IsBundle() {
		total, vip := p.BundlePrice()
		check(-1, total, vip)
	}
	for i, sp := range p.Specs {
		if sp.PriceOriginal != nil {
			check(i, sp.PriceFinal, sp.VIPPriceFinal)
		}
	}
	return errs
}

// newProduct gives a checked product its IDs, its default spec when it has
// none, and its converted prices (PR-13: the specs' too).
func newProduct(gb *groupbuy.GroupBuy, p *groupbuy.Product) *groupbuy.Product {
	p.ID = uuid.NewString()
	p.GroupBuyID = gb.ID
	if len(p.Specs) == 0 {
		p.Specs = []*groupbuy.ProductSpec{{Name: "", IsDefault: true}}
	}
	for _, sp := range p.Specs {
		sp.ID = uuid.NewString()
		sp.ProductID = p.ID
	}
	gb.RepriceProduct(p)
	return p
}

// BatchAddProducts adds many products at once, all or nothing (PR-08, A-16).
// Every item is checked and every problem collected; with any, or with
// dryRun, nothing is written and the result says so. A clean run creates
// them all, in the request's order, in one transaction. A spec with an ID is
// an item error (a new product has no specs yet), not an abort. Wrong access
// or size is an error of the whole request.
func (s *GroupBuyService) BatchAddProducts(ctx context.Context, groupBuyID string, in []ProductInput, dryRun bool) (*BatchAddResult, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	if len(in) == 0 {
		return nil, invalid("products 至少要有一項")
	}
	if len(in) > MaxBatchProducts {
		return nil, invalid("products 一次最多 %d 項", MaxBatchProducts)
	}
	c := caller{id: userID, role: role, ok: true}
	var keys []imageKeyUse
	for _, item := range in {
		keys = append(keys, productImageKeys(item)...)
	}
	imgs, err := s.checkImages(ctx, userID, role, keys)
	if err != nil {
		return nil, err
	}
	res := &BatchAddResult{}
	var would []*groupbuy.Product
	stored, err := s.repo.CreateProducts(ctx, groupBuyID, func(gb *groupbuy.GroupBuy) ([]*groupbuy.Product, bool, error) {
		if err := checkProductWrite(c, gb); err != nil {
			return nil, false, err
		}
		for i, item := range in {
			p, errs := checkProduct(item, gb.PricingMode, imgs, nil)
			np := newProduct(gb, p)
			errs = append(errs, priceLimitErrors(np)...)
			if item.Bundle != nil {
				errs = append(errs, ProductFieldError{SpecIndex: -1, Field: "bundle", Message: "批次建立不能建立套組，請用新增商品"})
			}
			for j, sp := range item.Specs {
				if sp.ID != "" {
					errs = append(errs, ProductFieldError{SpecIndex: j, Field: "id", Message: "新商品的規格不能帶 id"})
				}
			}
			for _, e := range errs {
				res.Errors = append(res.Errors, BatchItemError{ProductIndex: i, SpecIndex: e.SpecIndex, Field: e.Field, Message: e.Message})
			}
			would = append(would, np)
		}
		if len(res.Errors) > 0 {
			return nil, false, nil
		}
		return would, !dryRun, nil
	})
	if err != nil {
		return nil, err
	}
	if len(res.Errors) > 0 {
		return res, nil
	}
	if dryRun {
		res.Products = would
		return res, nil
	}
	res.Products, res.Written = stored, true
	return res, nil
}

// UpdateProduct replaces a product's fields and matches its specs by ID
// (A-1e, PR-06): a spec with an ID is updated, one without is added, and a
// spec of the product that the request leaves out is deleted unless an
// order item refers to it (PR-05). Empty specs keep a lone default spec as
// it is. A cap may not go below what is ordered (PR-07). sortOrder nil keeps
// the product's position.
func (s *GroupBuyService) UpdateProduct(ctx context.Context, productID string, in ProductInput, sortOrder *int) (*groupbuy.Product, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	imgs, err := s.checkImages(ctx, userID, role, productImageKeys(in))
	if err != nil {
		return nil, err
	}
	return s.repo.UpdateProduct(ctx, productID, func(tx groupbuy.ProductTx, gb *groupbuy.GroupBuy, cur *groupbuy.Product) (*groupbuy.Product, error) {
		if err := checkOneProductWrite(c, gb, cur); err != nil {
			return nil, err
		}
		// BD-03: which kind a product is was settled when it was added; a
		// proposed product is an ordinary one.
		if cur.IsBundle() != (in.Bundle != nil) {
			return nil, invalid("套組和一般商品不能互換，bundle 要照商品原本的種類送")
		}
		p, errs := checkProduct(in, gb.PricingMode, imgs, cur)
		if len(errs) > 0 {
			return nil, firstInvalid(errs)
		}
		// Who proposed it is not the request's to set, and the fee follows it
		// (PX-25).
		p.ID, p.GroupBuyID, p.SortOrder, p.ProposedBy = cur.ID, cur.GroupBuyID, cur.SortOrder, cur.ProposedBy
		if sortOrder != nil {
			p.SortOrder = *sortOrder
		}

		current := map[string]*groupbuy.ProductSpec{}
		var def *groupbuy.ProductSpec
		for _, sp := range cur.Specs {
			current[sp.ID] = sp
			if sp.IsDefault {
				def = sp
			}
		}
		if len(p.Specs) == 0 {
			if len(cur.Specs) != 1 || def == nil {
				return nil, invalid("要改成沒有變體，請送一個名稱為空的規格")
			}
			p.Specs = cur.Specs
		}

		kept := map[string]bool{}
		for _, sp := range p.Specs {
			if sp.ID == "" && sp.IsDefault && def != nil {
				sp.ID = def.ID
			}
			if sp.ID == "" {
				sp.ID = uuid.NewString()
			} else if current[sp.ID] == nil {
				return nil, ErrNotFound
			} else {
				kept[sp.ID] = true
			}
			sp.ProductID = cur.ID
		}

		var gone []*groupbuy.ProductSpec
		for _, sp := range cur.Specs {
			if !kept[sp.ID] {
				gone = append(gone, sp)
			}
		}
		if cur.IsBundle() {
			opened, live, err := tx.BundleCounts()
			if err != nil {
				return nil, err
			}
			// BD-04: what a bundle holds is what its owner answers for.
			if opened > 0 && (len(gone) > 0 || len(p.Specs) != len(cur.Specs) || slices.ContainsFunc(p.Specs, func(sp *groupbuy.ProductSpec) bool {
				old := current[sp.ID]
				return old == nil || old.BundleQuantity == nil || *old.BundleQuantity != *sp.BundleQuantity
			})) {
				return nil, failed("這項商品已經開過套組，子項目與每套幾個不能再改")
			}
			// BD-05
			if p.BundleMax < live {
				return nil, failed(fmt.Sprintf("已經開了 %d 套，最多幾套不能低於這個數", live))
			}
		}
		if len(gone) > 0 {
			referenced, err := tx.ReferencedSpecs()
			if err != nil {
				return nil, err
			}
			var names []string
			for _, sp := range gone {
				if referenced[sp.ID] {
					names = append(names, specLabel(sp))
				}
			}
			if len(names) > 0 {
				word := "規格"
				if cur.IsBundle() {
					word = "子項目"
				}
				return nil, failed("這些" + word + "已經有人訂，不能刪除：" + listNames(names, 10))
			}
		}

		// PR-07: the specs are locked, so OrderedQuantity is current.
		for _, sp := range p.Specs {
			old := current[sp.ID]
			if old == nil || sp.MaxQuantity == nil || (old.MaxQuantity != nil && *old.MaxQuantity == *sp.MaxQuantity) {
				continue
			}
			if *sp.MaxQuantity < old.OrderedQuantity {
				return nil, failed(fmt.Sprintf("「%s」已經訂了 %d 個，數量上限不能小於 %d", specLabel(old), old.OrderedQuantity, old.OrderedQuantity))
			}
		}

		gb.RepriceProduct(p)
		if errs := priceLimitErrors(p); len(errs) > 0 {
			return nil, firstInvalid(errs)
		}
		return p, nil
	})
}

// specLabel names a spec in a message; the default spec has no name.
func specLabel(sp *groupbuy.ProductSpec) string {
	if sp.IsDefault {
		return "（預設規格）"
	}
	return sp.Name
}

// DeleteProduct deletes a product with its specs, unless an order item
// refers to it (PR-05).
func (s *GroupBuyService) DeleteProduct(ctx context.Context, productID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.DeleteProduct(ctx, productID, func(tx groupbuy.ProductTx, gb *groupbuy.GroupBuy, cur *groupbuy.Product) error {
		if err := checkOneProductWrite(c, gb, cur); err != nil {
			return err
		}
		// BD-06: a failed bundle counts too.
		opened, _, err := tx.BundleCounts()
		if err != nil {
			return err
		}
		if opened > 0 {
			return failed("「" + cur.Name + "」開過套組，不能刪除")
		}
		referenced, err := tx.Referenced()
		if err != nil {
			return err
		}
		if referenced {
			return failed("「" + cur.Name + "」已經有人訂，不能刪除")
		}
		return nil
	})
}
