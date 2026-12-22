package s3store

// WithListPageSize gives a store over the same bucket whose listing asks for
// n keys per request, so a test can read several pages from few objects.
func WithListPageSize(s *Store, n int32) *Store {
	c := *s
	c.pageSize = n
	return &c
}
