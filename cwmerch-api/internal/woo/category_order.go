package woo

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"cwmerch-api/internal/db"
)

// Each product category can have its own order of products, chosen by hand:
// the ids, in order, in the category's term meta (WooCommerce ignores it).
// It replaces the "shop order" (menu_order, then name) of the category's
// products, its subcategories' included. A category without one is sorted as
// before, and the products the list doesn't have come after those it has.

const metaProductOrder = "_cwmerch_product_order"

// OrderedProduct is a line of a category's order screen.
type OrderedProduct struct {
	ID          uint64 `json:"id"`
	Name        string `json:"name"`
	SKU         string `json:"sku"`
	Status      string `json:"status"`
	StockStatus string `json:"stockStatus"`
	Image       *Image `json:"image"`
	// Ranked: in the saved order (false: a product added since).
	Ranked bool `json:"ranked"`
}

// CategoryProductOrder is the order of a category's products. Custom is false
// when none is saved: the products are then in the shop's default order.
type CategoryProductOrder struct {
	Custom   bool             `json:"custom"`
	Products []OrderedProduct `json:"products"`
}

// CategoryProductOrderInput is the whole order, first product first; an empty
// list goes back to the shop's default order.
type CategoryProductOrderInput struct {
	ProductIDs []uint64 `json:"productIds"`
}

// rankedOrder is the ORDER BY of the shop's default order, after the products
// of a saved order.
func rankedOrder(ids []uint64) string {
	const def = "p.menu_order ASC, p.post_title ASC, p.ID"
	if len(ids) == 0 {
		return def
	}
	var b strings.Builder
	b.WriteString("CASE p.ID")
	for i, id := range ids {
		b.WriteString(" WHEN " + strconv.FormatUint(id, 10) + " THEN " + strconv.Itoa(i))
	}
	return b.String() + " ELSE " + strconv.Itoa(len(ids)) + " END, " + def
}

func (s *Store) savedProductOrder(ctx context.Context, categoryID uint64) ([]uint64, error) {
	metas, err := s.termMetas(ctx, []uint64{categoryID})
	if err != nil {
		return nil, err
	}
	return uniqueIDs(ParseIDList(metas[categoryID][metaProductOrder])), nil
}

// ProductOrder is the order of a category's products, unpublished ones
// included (they keep their place until they are published again).
func (s *Store) ProductOrder(ctx context.Context, categoryID uint64) (CategoryProductOrder, error) {
	out := CategoryProductOrder{Products: []OrderedProduct{}}
	if _, err := s.Term(ctx, TaxCategory, categoryID); err != nil {
		return out, err
	}
	saved, err := s.savedProductOrder(ctx, categoryID)
	if err != nil {
		return out, err
	}
	cats, err := s.termAndChildren(ctx, TaxCategory, strconv.FormatUint(categoryID, 10))
	if err != nil {
		return out, err
	}
	listed, err := s.posts(ctx, s.DB, `p.post_type = 'product' AND p.post_status IN ('publish', 'draft', 'pending', 'private', 'future')
		AND p.ID IN (SELECT tr.object_id FROM `+s.T("term_relationships")+` tr JOIN `+s.T("term_taxonomy")+
		` tt ON tt.term_taxonomy_id = tr.term_taxonomy_id WHERE tt.taxonomy = ? AND tt.term_id IN (`+inList(cats)+`)) ORDER BY `+rankedOrder(saved), TaxCategory)
	if err != nil {
		return out, err
	}
	products, err := s.hydrate(ctx, listed, false)
	if err != nil {
		return out, err
	}
	out.Custom = len(saved) > 0
	for _, p := range products {
		line := OrderedProduct{ID: p.ID, Name: p.Name, SKU: p.SKU, Status: p.Status, StockStatus: p.StockStatus, Ranked: containsID(saved, p.ID)}
		if len(p.Images) > 0 {
			line.Image = &p.Images[0]
		}
		out.Products = append(out.Products, line)
	}
	return out, nil
}

// SetProductOrder saves the order of a category's products. The ids that
// aren't in the category (a product removed meanwhile) are left out.
func (s *Store) SetProductOrder(ctx context.Context, categoryID uint64, ids []uint64) (CategoryProductOrder, error) {
	current, err := s.ProductOrder(ctx, categoryID)
	if err != nil {
		return current, err
	}
	in := map[uint64]bool{}
	for _, p := range current.Products {
		in[p.ID] = true
	}
	kept := []uint64{}
	for _, id := range uniqueIDs(ids) {
		if in[id] {
			kept = append(kept, id)
		}
	}
	if len(ids) > 0 && len(kept) == 0 {
		return current, refuse(400, "errors.productOrderEmpty", "None of these products is in the category")
	}
	err = s.DB.InTx(ctx, func(tx *sql.Tx) error { return s.saveProductOrder(ctx, tx, categoryID, kept) })
	if err != nil {
		return current, err
	}
	return s.ProductOrder(ctx, categoryID)
}

func (s *Store) saveProductOrder(ctx context.Context, q db.Querier, categoryID uint64, ids []uint64) error {
	if len(ids) == 0 {
		_, err := q.ExecContext(ctx, `DELETE FROM `+s.T("termmeta")+` WHERE term_id = ? AND meta_key = ?`, categoryID, metaProductOrder)
		return err
	}
	return s.setTermMeta(ctx, q, categoryID, metaProductOrder, joinIDs(ids))
}

// leaveProductOrders takes a product out of the saved orders of the categories
// it is no longer in (nor in one of their subcategories): the others keep
// their order, and the product comes last if it is put back.
func (s *Store) leaveProductOrders(ctx context.Context, q db.Querier, productID uint64) error {
	orders := map[uint64][]uint64{}
	rows, err := q.QueryContext(ctx, `SELECT term_id, meta_value FROM `+s.T("termmeta")+` WHERE meta_key = ?`, metaProductOrder)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uint64
		var v sql.NullString
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return err
		}
		if ids := uniqueIDs(ParseIDList(v.String)); containsID(ids, productID) {
			orders[id] = ids
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(orders) == 0 {
		return err
	}
	parents, in := map[uint64]uint64{}, []uint64{}
	rows, err = q.QueryContext(ctx, `SELECT tt.term_id, tt.parent, CASE WHEN tr.object_id IS NULL THEN 0 ELSE 1 END FROM `+s.T("term_taxonomy")+` tt LEFT JOIN `+
		s.T("term_relationships")+` tr ON tr.term_taxonomy_id = tt.term_taxonomy_id AND tr.object_id = ? WHERE tt.taxonomy = ?`, productID, TaxCategory)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, parent uint64
		var has int
		if err := rows.Scan(&id, &parent, &has); err != nil {
			rows.Close()
			return err
		}
		parents[id] = parent
		if has == 1 {
			in = append(in, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	member := withAncestors(in, parents)
	for categoryID, ids := range orders {
		if member[categoryID] {
			continue
		}
		if err := s.saveProductOrder(ctx, q, categoryID, withoutID(ids, productID)); err != nil {
			return err
		}
	}
	return nil
}

// withAncestors is the categories and all those above them.
func withAncestors(ids []uint64, parents map[uint64]uint64) map[uint64]bool {
	out := map[uint64]bool{}
	for _, id := range ids {
		for id != 0 && !out[id] {
			out[id] = true
			id = parents[id]
		}
	}
	return out
}

func withoutID(ids []uint64, id uint64) []uint64 {
	out := []uint64{}
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}
