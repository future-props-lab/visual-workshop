package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/visual-workshop/internal/project"
	"net/url"
)

// Previews are read projections of current canvas selections. Historical
// outputs belonging to removed nodes cannot become a project's cover.
func projectPreview(ctx context.Context, q deletionQuery, owner, id string) (map[string]any, error) {
	canvas, e := loadCanvas(ctx, q, owner, id)
	if e != nil {
		return nil, e
	}
	var nodes []map[string]any
	if e = json.Unmarshal(canvas.Nodes, &nodes); e != nil {
		return nil, e
	}
	byID := map[string]map[string]any{}
	text := ""
	for _, n := range nodes {
		byID[fieldString(n, "id")] = n
		if text == "" && fieldString(n, "kind") == "text" {
			text = fieldString(n, "text")
		}
	}
	runes := []rune(text)
	if len(runes) > 400 {
		text = string(runes[:400])
	}
	urls := []string{}
	seen := map[string]bool{}
	add := func(asset string) {
		if asset != "" && len(urls) < 4 && !seen[asset] {
			seen[asset] = true
			urls = append(urls, "/v1/files/"+url.PathEscape(asset)+"/thumbnail?size=640")
		}
	}
	rows, e := q.QueryContext(ctx, `SELECT o.node_id,o.id,o.asset_id,o.kind,o.is_final FROM visual_node_outputs o JOIN visual_workshop_projects p ON p.id=o.project_id WHERE p.owner_user_id=? AND p.id=? ORDER BY o.created_at DESC,o.id DESC`, owner, id)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var node, out, kind string
		var asset sql.NullString
		var final bool
		if e = rows.Scan(&node, &out, &asset, &kind, &final); e != nil {
			break
		}
		n, ok := byID[node]
		if !ok || (kind != "image" && kind != "video") || !asset.Valid {
			continue
		}
		chosen := fieldString(n, "final_output_id")
		if chosen != "" && chosen != out || chosen == "" && !final {
			continue
		}
		add(asset.String)
	}
	re := rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if re != nil {
		return nil, re
	}
	for i := len(nodes) - 1; i >= 0; i-- {
		n := nodes[i]
		kind := fieldString(n, "kind")
		if (kind == "image" || kind == "video") && fieldString(n, "final_output_id") == "" {
			add(fieldString(n, "asset_id"))
		}
	}
	kind := "empty"
	if len(urls) > 0 {
		kind = "image"
	} else if text != "" {
		kind = "text"
	}
	raw, e := jsonio.PythonJSONASCII([]any{canvas.Revision, urls, text})
	if e != nil {
		return nil, e
	}
	sum := sha256.Sum256(raw)
	return map[string]any{"kind": kind, "version": hex.EncodeToString(sum[:])[:24], "urls": urls, "text": text, "label": "", "peaks": []float64{}, "cells": []any{}, "source_revision": nil, "source_id": nil, "source_time": 0}, nil
}

func (s *Projects) withPreview(ctx context.Context, owner string, p project.Project) (project.Project, error) {
	preview, e := projectPreview(ctx, s.db, owner, p.ID)
	p.Preview = preview
	return p, e
}
