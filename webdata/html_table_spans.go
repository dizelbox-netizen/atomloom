package webdata

import (
	"encoding/json"

	al "github.com/dizelbox-netizen/atomloom"
	"golang.org/x/net/html"
)

const (
	spanTableRows        = 256
	spanTableCols        = 64
	spanTableSlots       = 8192
	spanTableExtent      = 32
	spanTableResultBytes = 512 << 10
)

func spanExtent(n *html.Node, key string) (int, error) {
	value, seen := 1, false
	for _, a := range n.Attr {
		if a.Namespace != "" || a.Key != key {
			continue
		}
		if seen || a.Val == "" || a.Val[0] == '0' {
			return 0, al.Reject(al.Invalid)
		}
		seen, value = true, 0
		for _, c := range a.Val {
			if c < '0' || c > '9' {
				return 0, al.Reject(al.Invalid)
			}
			if value <= spanTableExtent {
				value = value*10 + int(c-'0')
			}
		}
		if value > spanTableExtent {
			return 0, al.Reject(al.Limit)
		}
	}
	return value, nil
}

func htmlSpanTable(root *html.Node, in al.Inputs) (any, error) {
	index := in["index"].(int64)
	if index < 0 {
		return nil, al.Reject(al.Invalid)
	}
	if index >= htmlDocMaxValues {
		return nil, al.Reject(al.Limit)
	}
	var table *html.Node
	if e := htmlDocVisit(root, func(n *html.Node) (bool, error) {
		if table != nil || htmlDocSkip(n) {
			return false, nil
		}
		if !htmlDocIs(n, "table") {
			return true, nil
		}
		if index == 0 {
			table = n
		}
		index--
		return false, nil
	}); e != nil {
		return nil, e
	}
	if table == nil {
		return nil, al.Reject(al.Invalid)
	}
	if e := htmlDocVisit(table, func(n *html.Node) (bool, error) {
		if htmlDocIs(n, "table") {
			return false, al.Reject(al.Invalid)
		}
		return true, nil
	}); e != nil {
		return nil, e
	}

	var rows []*html.Node
	var groupEnds []int
	appendRow := func(row *html.Node) error {
		if len(rows) == spanTableRows {
			return al.Reject(al.Limit)
		}
		rows = append(rows, row)
		return nil
	}
	closeGroup := func() {
		for len(groupEnds) < len(rows) {
			groupEnds = append(groupEnds, len(rows))
		}
	}
	for ch := table.FirstChild; ch != nil; ch = ch.NextSibling {
		if htmlDocIs(ch, "tr") {
			if e := appendRow(ch); e != nil {
				return nil, e
			}
			continue
		}
		closeGroup() // consecutive direct rows, if any, form one group
		if htmlDocIs(ch, "thead") || htmlDocIs(ch, "tbody") || htmlDocIs(ch, "tfoot") {
			for row := ch.FirstChild; row != nil; row = row.NextSibling {
				if htmlDocIs(row, "tr") {
					if e := appendRow(row); e != nil {
						return nil, e
					}
				}
			}
			closeGroup()
		}
	}
	closeGroup()
	if len(rows) == 0 {
		return nil, al.Reject(al.Invalid)
	}

	// Zero internally denotes an unoccupied slot; an origin ID is stored plus one.
	grid := make([][spanTableCols]int, len(rows))
	cells := make([]any, 0)
	width, slots, cellBytes := 0, 0, 0
	for r, row := range rows {
		c := 0
		for n := row.FirstChild; n != nil; n = n.NextSibling {
			if !htmlDocIs(n, "td") && !htmlDocIs(n, "th") {
				continue
			}
			for c < spanTableCols && grid[r][c] != 0 {
				c++
			}
			down, e := spanExtent(n, "rowspan")
			if e != nil {
				return nil, e
			}
			across, e := spanExtent(n, "colspan")
			if e != nil {
				return nil, e
			}
			if r+down > groupEnds[r] {
				return nil, al.Reject(al.Invalid)
			}
			if c+across > spanTableCols || slots+across*down > spanTableSlots {
				return nil, al.Reject(al.Limit)
			}
			for y := r; y < r+down; y++ {
				for x := c; x < c+across; x++ {
					if grid[y][x] != 0 {
						return nil, al.Reject(al.Invalid)
					}
					grid[y][x] = len(cells) + 1
				}
			}
			text, e := htmlDocText(n)
			if e != nil {
				return nil, e
			}
			cell := al.Inputs{"row": int64(r), "column": int64(c), "rowspan": int64(down), "colspan": int64(across), "kind": n.Data, "text": text}
			b, e := json.Marshal(cell)
			if e != nil {
				return nil, al.Reject(al.Invalid)
			}
			cellBytes += len(b) + 1
			if cellBytes > spanTableResultBytes {
				return nil, al.Reject(al.Limit)
			}
			cells = append(cells, cell)
			slots += across * down
			c += across
			width = max(width, c)
		}
	}
	if width == 0 {
		return nil, al.Reject(al.Invalid)
	}
	owners := make([]any, len(rows))
	for r, row := range grid {
		ownerRow := make([]any, width)
		for c, id := range row[:width] {
			if id == 0 {
				return nil, al.Reject(al.Invalid)
			}
			ownerRow[c] = int64(id - 1)
		}
		owners[r] = ownerRow
	}
	result := al.Inputs{"owners": owners, "cells": cells}
	wire, e := json.Marshal(result)
	if e != nil {
		return nil, al.Reject(al.Invalid)
	}
	if len(wire) > spanTableResultBytes {
		return nil, al.Reject(al.Limit)
	}
	return result, nil
}
