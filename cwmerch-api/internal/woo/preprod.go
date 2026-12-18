package woo

import "context"

// Preprod tells whether the storefront is reserved to the shop's
// administrators (ShopConfig.Preprod).
func (s *Store) Preprod(ctx context.Context) bool {
	c := s.ShopConfig(ctx)
	return c.Preprod != nil && *c.Preprod
}
