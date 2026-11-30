package kinghistorian

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

type Tag struct {
	ID          string
	Name        string
	Description string
}

// Tags reads the configured project's KH catalog. The same gate protects the
// short-lived catalog snapshot and the gateway session.
func (c *Client) Tags(ctx context.Context) ([]Tag, error) {
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if time.Now().Before(c.tagsUntil) {
		return c.tags, nil
	}
	conditions := make([]dictionary, 0, 12)
	for template := uint64(8070450536542896129); template <= 8070450536542896140; template++ {
		conditions = append(conditions, dict(integer("mode", 15),
			uint64Field("copyid", strconv.FormatUint(template, 10)),
			stringsField("returnfields", "$id", "$name", "$description")))
	}
	groups, err := c.queryLocked(ctx, 3002, conditions)
	if err != nil {
		return nil, fmt.Errorf("读取 KingHistorian 测点目录: %w", err)
	}
	tags := make([]Tag, 0)
	for _, group := range groups {
		for _, row := range group {
			id, err := strconv.ParseUint(fmt.Sprint(row["$id"]), 10, 64)
			name, _ := row["$name"].(string)
			description, _ := row["$description"].(string)
			if err == nil && id != 0 && (name != "" || description != "") {
				tags = append(tags, Tag{strconv.FormatUint(id, 10), name, description})
			}
		}
	}
	c.tags = tags
	c.tagsUntil = time.Now().Add(time.Minute)
	return tags, nil
}
