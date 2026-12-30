package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// collectPages pages a list endpoint to exhaustion and returns all items.
func collectPages[T any](
	ctx context.Context,
	listPage func(ctx context.Context, page, pageSize int) ([]T, error),
) ([]T, error) {
	const pageSize = 100
	var all []T
	for page := 1; ; page++ {
		items, err := listPage(ctx, page, pageSize)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < pageSize {
			return all, nil
		}
	}
}

// sharedList returns the full list of one parent. The resources of that
// parent that read at the same time share one request: see listCache. A
// caller must not change the items.
func sharedList[T any](
	ctx context.Context,
	cache *listCache[listID, T],
	id listID,
	listPage func(ctx context.Context, page, pageSize int) ([]T, error),
) ([]T, error) {
	return cache.get(ctx, id, func(ctx context.Context) ([]T, error) {
		var item T
		tflog.Debug(ctx, "Request a list that resources share", map[string]any{
			"item":   fmt.Sprintf("%T", item),
			"parent": id.parent,
		})
		return collectPages(ctx, listPage)
	})
}

// findInList returns the first item of the shared list that matches pred, or
// the zero value (nil for a pointer T) when no item matches. This is the Read
// of a resource whose API has no route for one item.
func findInList[T any](
	ctx context.Context,
	cache *listCache[listID, T],
	id listID,
	listPage func(ctx context.Context, page, pageSize int) ([]T, error),
	pred func(T) bool,
) (T, error) {
	var zero T
	items, err := sharedList(ctx, cache, id, listPage)
	if err != nil {
		return zero, err
	}
	for _, item := range items {
		if pred(item) {
			return item, nil
		}
	}
	return zero, nil
}
