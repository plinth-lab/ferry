package sync

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ferry/internal/config"
)

const maxSyncPinnedImageBytes = 1536 * 1024 // 1.5 MiB cap per pinned image in cloud snapshot

type diskQuickState struct {
	Boards  []SyncPinboard    `json:"boards"`
	History []json.RawMessage `json:"history"`
	Pinned  []diskQuickItem   `json:"pinned"`
}

type diskQuickItem struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Title          string `json:"title,omitempty"`
	Text           string `json:"text,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	CharCount      int    `json:"char_count,omitempty"`
	ImageID        string `json:"image_id,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	FileName       string `json:"file_name,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	FileSize       int64  `json:"file_size,omitempty"`
	SourceApp      string `json:"source_app,omitempty"`
	SourceBundleID string `json:"source_bundle_id,omitempty"`
	SourceIconID   string `json:"source_icon_id,omitempty"`
	SourceDevice   string `json:"source_device,omitempty"`
	GroupID        string `json:"group_id,omitempty"`
	PinboardID     string `json:"pinboard_id,omitempty"`
	ContentHash    string `json:"content_hash,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

func quickStateFile(st *config.Store) string {
	return filepath.Join(st.DataDir(), "connect", "quickpanel.json")
}

func quickImagesFolder(st *config.Store) string {
	return filepath.Join(st.DataDir(), "connect", "clip_images")
}

// loadPinboardsFromStore reads Pinboards and Pinned items directly from <dataDir>/connect/quickpanel.json.
func loadPinboardsFromStore(st *config.Store) ([]SyncPinboard, []SyncPinnedItem) {
	raw, err := os.ReadFile(quickStateFile(st))
	if err != nil {
		return nil, nil
	}
	var qs diskQuickState
	if json.Unmarshal(raw, &qs) != nil {
		return nil, nil
	}
	boards := append([]SyncPinboard(nil), qs.Boards...)
	items := make([]SyncPinnedItem, 0, len(qs.Pinned))
	imgDir := quickImagesFolder(st)
	for _, it := range qs.Pinned {
		if strings.TrimSpace(it.ID) == "" || strings.TrimSpace(it.PinboardID) == "" {
			continue
		}
		si := SyncPinnedItem{
			ID:          it.ID,
			Kind:        it.Kind,
			Title:       it.Title,
			Text:        it.Text,
			Keyword:     it.Keyword,
			CharCount:   it.CharCount,
			ImageID:     it.ImageID,
			Width:       it.Width,
			Height:      it.Height,
			FileName:    it.FileName,
			FileSize:    it.FileSize,
			PinboardID:  it.PinboardID,
			ContentHash: it.ContentHash,
			CreatedAt:   it.CreatedAt,
		}
		if it.Kind == "image" && it.ImageID != "" {
			clean := filepath.Base(strings.TrimSuffix(it.ImageID, ".png"))
			if data, err := os.ReadFile(filepath.Join(imgDir, clean+".png")); err == nil && len(data) > 0 && len(data) <= maxSyncPinnedImageBytes {
				si.ImageBase64 = base64.StdEncoding.EncodeToString(data)
			}
		}
		items = append(items, si)
	}
	return boards, items
}

// applyPinboardsToStore writes merged or overwritten Pinboards + Pinned items back to quickpanel.json,
// preserving local transient clipboard history untouched.
func applyPinboardsToStore(st *config.Store, incomingBoards []SyncPinboard, incomingItems []SyncPinnedItem, overwrite bool) error {
	if !overwrite && len(incomingBoards) == 0 && len(incomingItems) == 0 {
		return nil
	}
	dir := filepath.Join(st.DataDir(), "connect")
	imgDir := quickImagesFolder(st)
	_ = os.MkdirAll(imgDir, 0o700)

	var qs diskQuickState
	if raw, err := os.ReadFile(quickStateFile(st)); err == nil {
		_ = json.Unmarshal(raw, &qs)
	}

	materializeItem := func(si SyncPinnedItem) diskQuickItem {
		imgID := si.ImageID
		if si.Kind == "image" && si.ImageBase64 != "" {
			if rawImg, err := base64.StdEncoding.DecodeString(si.ImageBase64); err == nil && len(rawImg) > 0 {
				if imgID == "" {
					imgID = "qimg-" + strings.TrimPrefix(si.ID, "qpin-")
				}
				clean := filepath.Base(strings.TrimSuffix(imgID, ".png"))
				dst := filepath.Join(imgDir, clean+".png")
				if _, statErr := os.Stat(dst); statErr != nil {
					_ = os.WriteFile(dst, rawImg, 0o600)
				}
				imgID = clean
			}
		}
		return diskQuickItem{
			ID:          si.ID,
			Kind:        si.Kind,
			Title:       si.Title,
			Text:        si.Text,
			Keyword:     si.Keyword,
			CharCount:   si.CharCount,
			ImageID:     imgID,
			Width:       si.Width,
			Height:      si.Height,
			FileName:    si.FileName,
			FileSize:    si.FileSize,
			PinboardID:  si.PinboardID,
			ContentHash: si.ContentHash,
			CreatedAt:   si.CreatedAt,
		}
	}

	if overwrite {
		qs.Boards = append([]SyncPinboard(nil), incomingBoards...)
		qs.Pinned = make([]diskQuickItem, 0, len(incomingItems))
		for _, si := range incomingItems {
			qs.Pinned = append(qs.Pinned, materializeItem(si))
		}
	} else {
		// Merge boards by ID (update existing, append new)
		boardIdx := make(map[string]int, len(qs.Boards))
		for i, b := range qs.Boards {
			boardIdx[b.ID] = i
		}
		for _, nb := range incomingBoards {
			if nb.ID == "" {
				continue
			}
			if idx, ok := boardIdx[nb.ID]; ok {
				qs.Boards[idx] = nb
			} else {
				boardIdx[nb.ID] = len(qs.Boards)
				qs.Boards = append(qs.Boards, nb)
			}
		}
		// Merge pinned items by ID or (PinboardID + ContentHash)
		itemIdx := make(map[string]int, len(qs.Pinned))
		hashKey := make(map[string]int, len(qs.Pinned))
		for i, it := range qs.Pinned {
			itemIdx[it.ID] = i
			if it.ContentHash != "" {
				hashKey[it.PinboardID+"|"+it.ContentHash] = i
			}
		}
		for _, si := range incomingItems {
			if si.ID == "" || si.PinboardID == "" {
				continue
			}
			mat := materializeItem(si)
			if idx, ok := itemIdx[mat.ID]; ok {
				qs.Pinned[idx] = mat
			} else if mat.ContentHash != "" {
				if idx, ok := hashKey[mat.PinboardID+"|"+mat.ContentHash]; ok {
					qs.Pinned[idx] = mat
					continue
				}
				itemIdx[mat.ID] = len(qs.Pinned)
				hashKey[mat.PinboardID+"|"+mat.ContentHash] = len(qs.Pinned)
				qs.Pinned = append(qs.Pinned, mat)
			} else {
				itemIdx[mat.ID] = len(qs.Pinned)
				qs.Pinned = append(qs.Pinned, mat)
			}
		}
	}

	sort.Slice(qs.Boards, func(i, j int) bool {
		if qs.Boards[i].Order != qs.Boards[j].Order {
			return qs.Boards[i].Order < qs.Boards[j].Order
		}
		return qs.Boards[i].CreatedAt < qs.Boards[j].CreatedAt
	})
	sort.Slice(qs.Pinned, func(i, j int) bool {
		return qs.Pinned[i].CreatedAt > qs.Pinned[j].CreatedAt
	})

	if qs.Boards == nil {
		qs.Boards = []SyncPinboard{}
	}
	if qs.History == nil {
		qs.History = []json.RawMessage{}
	}
	if qs.Pinned == nil {
		qs.Pinned = []diskQuickItem{}
	}
	raw, err := json.MarshalIndent(qs, "", "  ")
	if err != nil {
		return err
	}
	_ = os.MkdirAll(dir, 0o700)
	tmp := quickStateFile(st) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, quickStateFile(st))
}

func mergePinboards3Way(
	base *ConfigSnapshot,
	local, remote ConfigSnapshot,
	tombstones map[string]int64,
	addTomb func(string, int64),
	now int64,
) ([]SyncPinboard, []SyncPinnedItem) {
	baseBoards := map[string]SyncPinboard{}
	baseItems := map[string]SyncPinnedItem{}
	if base != nil {
		for _, b := range base.Pinboards {
			baseBoards[b.ID] = b
		}
		for _, it := range base.PinnedItems {
			baseItems[it.ID] = it
		}
	}

	localBoards := map[string]SyncPinboard{}
	for _, b := range local.Pinboards {
		localBoards[b.ID] = b
	}
	remoteBoards := map[string]SyncPinboard{}
	for _, b := range remote.Pinboards {
		remoteBoards[b.ID] = b
	}
	for id := range baseBoards {
		if _, ok := localBoards[id]; !ok {
			addTomb("pb:"+id, now)
		}
		if _, ok := remoteBoards[id]; !ok {
			addTomb("pb:"+id, remote.UpdatedAt)
		}
	}

	// Merge pinboards
	boardSeen := map[string]bool{}
	var mergedBoards []SyncPinboard
	pickBoard := func(id string) {
		if boardSeen[id] {
			return
		}
		boardSeen[id] = true
		if _, dead := tombstones["pb:"+id]; dead {
			return
		}
		lb, lOk := localBoards[id]
		rb, rOk := remoteBoards[id]
		bb, bOk := baseBoards[id]
		if lOk && rOk {
			if bOk && rb == bb && lb != bb {
				mergedBoards = append(mergedBoards, lb)
			} else if local.UpdatedAt > remote.UpdatedAt && (!bOk || lb != bb) && rb == bb {
				mergedBoards = append(mergedBoards, lb)
			} else {
				mergedBoards = append(mergedBoards, rb)
			}
		} else if lOk {
			mergedBoards = append(mergedBoards, lb)
		} else if rOk {
			mergedBoards = append(mergedBoards, rb)
		}
	}
	for _, b := range remote.Pinboards {
		pickBoard(b.ID)
	}
	for _, b := range local.Pinboards {
		pickBoard(b.ID)
	}
	sort.Slice(mergedBoards, func(i, j int) bool {
		if mergedBoards[i].Order != mergedBoards[j].Order {
			return mergedBoards[i].Order < mergedBoards[j].Order
		}
		return mergedBoards[i].CreatedAt < mergedBoards[j].CreatedAt
	})

	validBoard := map[string]bool{}
	for _, b := range mergedBoards {
		validBoard[b.ID] = true
	}

	// Detect deleted pinned items relative to base
	localItems := map[string]SyncPinnedItem{}
	for _, it := range local.PinnedItems {
		localItems[it.ID] = it
	}
	remoteItems := map[string]SyncPinnedItem{}
	for _, it := range remote.PinnedItems {
		remoteItems[it.ID] = it
	}
	for id := range baseItems {
		if _, ok := localItems[id]; !ok {
			addTomb("qpin:"+id, now)
		}
		if _, ok := remoteItems[id]; !ok {
			addTomb("qpin:"+id, remote.UpdatedAt)
		}
	}

	itemSeen := map[string]bool{}
	hashSeen := map[string]bool{}
	var mergedItems []SyncPinnedItem
	pickItem := func(id string) {
		if itemSeen[id] {
			return
		}
		itemSeen[id] = true
		if _, dead := tombstones["qpin:"+id]; dead {
			return
		}
		li, lOk := localItems[id]
		ri, rOk := remoteItems[id]
		bi, bOk := baseItems[id]
		var chosen SyncPinnedItem
		if lOk && rOk {
			chosen = ri
			if bOk {
				if li.Title != bi.Title && ri.Title == bi.Title {
					chosen.Title = li.Title
				}
				if li.Text != bi.Text && ri.Text == bi.Text {
					chosen.Text = li.Text
					chosen.CharCount = li.CharCount
					chosen.Kind = li.Kind
					chosen.ContentHash = li.ContentHash
				}
				if li.Keyword != bi.Keyword && ri.Keyword == bi.Keyword {
					chosen.Keyword = li.Keyword
				}
				if li.PinboardID != bi.PinboardID && ri.PinboardID == bi.PinboardID {
					chosen.PinboardID = li.PinboardID
				}
			}
		} else if lOk {
			chosen = li
		} else if rOk {
			chosen = ri
		} else {
			return
		}
		if !validBoard[chosen.PinboardID] {
			return
		}
		if chosen.ContentHash != "" {
			hk := chosen.PinboardID + "|" + chosen.ContentHash
			if hashSeen[hk] {
				return
			}
			hashSeen[hk] = true
		}
		mergedItems = append(mergedItems, chosen)
	}
	for _, it := range remote.PinnedItems {
		pickItem(it.ID)
	}
	for _, it := range local.PinnedItems {
		pickItem(it.ID)
	}
	sort.Slice(mergedItems, func(i, j int) bool {
		return mergedItems[i].CreatedAt > mergedItems[j].CreatedAt
	})
	return mergedBoards, mergedItems
}
