package internal

import (
	"container/list"
	"context"
	"crypto/md5"
	"encoding/hex"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	iconSourceMaxAge = time.Minute
	iconSourceLimit  = 4096
	iconLoadLimit    = 8
)

type cachedIcon struct {
	hash          string
	png           []byte
	lastRequested time.Time
}

type iconSource struct {
	path      string
	info      os.FileInfo
	hash      string
	expiresAt time.Time
}

type iconLoad struct {
	done chan struct{}
	icon *cachedIcon
	err  error
}

// IconCache shares icons between folder listings and image requests.
type IconCache struct {
	mu          sync.Mutex
	limit       int
	load        func(string) ([]byte, error)
	icons       map[string]*cachedIcon
	sources     map[string]*list.Element
	sourceOrder list.List
	loading     map[string]*iconLoad
	loadSlots   chan struct{}
}

func NewIconCache(limit int) *IconCache {
	return newIconCache(limit, getIconPNG)
}

func newIconCache(limit int, load func(string) ([]byte, error)) *IconCache {
	return &IconCache{
		limit:     limit,
		load:      load,
		icons:     make(map[string]*cachedIcon),
		sources:   make(map[string]*list.Element),
		loading:   make(map[string]*iconLoad),
		loadSlots: make(chan struct{}, iconLoadLimit),
	}
}

func (c *IconCache) byHash(hash string) *cachedIcon {
	c.mu.Lock()
	defer c.mu.Unlock()
	icon := c.icons[hash]
	if icon != nil {
		icon.lastRequested = time.Now()
	}
	return icon
}

func (c *IconCache) sourceForHash(hash string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	for entry := c.sourceOrder.Front(); entry != nil; entry = entry.Next() {
		source := entry.Value.(iconSource)
		if source.hash == hash {
			return source.path
		}
	}
	return ""
}

func (c *IconCache) populateFolderIconURLs(ctx context.Context, directory, urlPrefix string, entries []WS_FileEntry) {
	if c.limit <= 0 {
		return
	}
	workers := min(iconLoadLimit, len(entries))
	var wg sync.WaitGroup
	for offset := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := offset; i < len(entries) && ctx.Err() == nil; i += workers {
				path := filepath.Join(directory, entries[i].WS_Name)
				if info := statIconSource(path); info != nil {
					if hash := c.hashForSource(path, info); hash != "" {
						entries[i].WS_IconURL = template.URL(urlPrefix + strings.TrimPrefix(iconHashURL(hash), "/"))
					}
				}
			}
		}()
	}
	wg.Wait()
}

func (c *IconCache) hashForSource(path string, info os.FileInfo) string {
	c.mu.Lock()
	if entry := c.sources[path]; entry != nil {
		source := entry.Value.(iconSource)
		if source.matches(info) {
			c.sourceOrder.MoveToFront(entry)
			c.mu.Unlock()
			return source.hash
		}
	}
	c.mu.Unlock()
	icon, err := c.loadSource(path, info, false)
	if err != nil {
		return ""
	}
	return icon.hash
}

func (source iconSource) matches(info os.FileInfo) bool {
	return time.Now().Before(source.expiresAt) && os.SameFile(info, source.info) &&
		info.ModTime().Equal(source.info.ModTime()) && info.Size() == source.info.Size()
}

func (c *IconCache) forSource(path string, info os.FileInfo) (*cachedIcon, error) {
	return c.loadSource(path, info, true)
}

func (c *IconCache) loadSource(path string, info os.FileInfo, requested bool) (*cachedIcon, error) {
	c.mu.Lock()
	if entry := c.sources[path]; entry != nil {
		source := entry.Value.(iconSource)
		icon := c.icons[source.hash]
		if icon != nil && source.matches(info) {
			if requested {
				icon.lastRequested = time.Now()
			}
			c.sourceOrder.MoveToFront(entry)
			c.mu.Unlock()
			return icon, nil
		}
	}

	if pending := c.loading[path]; pending != nil {
		c.mu.Unlock()
		<-pending.done
		if requested && pending.icon != nil {
			c.mu.Lock()
			pending.icon.lastRequested = time.Now()
			c.mu.Unlock()
		}
		return pending.icon, pending.err
	}
	pending := &iconLoad{done: make(chan struct{})}
	c.loading[path] = pending
	c.mu.Unlock()

	c.loadSlots <- struct{}{}
	png, err := c.load(path)
	<-c.loadSlots
	var hash string
	if err == nil {
		sum := md5.Sum(png)
		hash = hex.EncodeToString(sum[:])
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		now := time.Now()
		icon := c.icons[hash]
		if icon == nil {
			icon = &cachedIcon{hash: hash, png: png}
			if c.limit > 0 {
				if len(c.icons) >= c.limit {
					c.removeOldestIcon()
				}
				c.icons[hash] = icon
			}
		}
		if requested {
			icon.lastRequested = now
		}
		pending.icon = icon
		if c.limit > 0 {
			if entry := c.sources[path]; entry != nil {
				c.removeSource(entry)
			}
			if len(c.sources) >= iconSourceLimit {
				c.removeSource(c.sourceOrder.Back())
			}
			c.sources[path] = c.sourceOrder.PushFront(iconSource{
				path: path, info: info, hash: hash, expiresAt: now.Add(iconSourceMaxAge),
			})
		}
	}
	pending.err = err
	delete(c.loading, path)
	close(pending.done)
	return pending.icon, pending.err
}

func (c *IconCache) removeSource(entry *list.Element) {
	delete(c.sources, entry.Value.(iconSource).path)
	c.sourceOrder.Remove(entry)
}

func (c *IconCache) removeOldestIcon() {
	var oldest *cachedIcon
	for _, icon := range c.icons {
		if oldest == nil || icon.lastRequested.Before(oldest.lastRequested) {
			oldest = icon
		}
	}
	delete(c.icons, oldest.hash)
}
