# Folder-Web-Sarver
Folder Web Server allows you to view the contents of multiple folders in your browser.

> [!IMPORTANT]
> for macOS

> [Japanese README](./README_JP.md)
 
## Discription

+ Allows you to view the contents of a specified folder in a browser.
+ For image files, a dedicated HTML page allows easy browsing.
  + Image browsing uses horizontal scrolling.
  + Images on the same level can be viewed by scrolling horizontally, giving the feeling of turning a page.
  + If a file named `__option_R2L__` is present in the folder, the horizontal scrolling direction will be reversed.
+ Server settings are configured using the settings.json file located on the same level.

## setting.json

```json
{
	"config": {
		"server": {
			"port": 9999,
			"iconCacheMaxEntries": 100
		},
		"templates": {
			"index": "./Templates/index.html",
			"folder": "./Templates/folder.html",
			"image": "./Templates/image.html",
			"imageR2L": "./Templates/imageR2L.html",
			"imageU2D": "./Templates/imageU2D.html",
			"image360VR": "./Templates/image360VR.html",
			"movie": "./Templates/movie.html",
			"markdown": "./Templates/markdown.html",
			"404": "./Templates/404.html"
		}
	},
	"folders": [
		"/VolumeA/Folder-1/",
		"/VolumeB/Folder-2/",
		"/VolumeB/Folder-3/"
	],
	"ignores": [
		"\\..*",
		"Icon"
	]
}
```

## Icon cache

The server computes the MD5 of the PNG bytes returned by `getIcon` and serves the image at `/icon/<md5>.png`. The bundled folder template writes a relative URL into each `img src` so it resolves within the public path when served behind a reverse proxy. Files and folders with identical PNGs share the same image and cache entry. The first folder listing resolves its icons before sending the HTML.

- `config.server.iconCacheMaxEntries` limits the number of distinct icons kept in memory across the server. It defaults to 100. Set it to `0` to disable the cache. The server reads the setting at startup and starts with an empty cache.
- When the cache is full, adding a distinct icon evicts the one the server received a request for least recently. Displaying an icon from the browser cache leaves that timestamp unchanged. `config.server.imageMaxAge` sets the browser cache lifetime in seconds for hash URLs.
- When an image has been evicted, the server can regenerate it if it still knows the source. The bundled template retries the source `.icon` URL if the hash URL fails. Custom templates can use `WS_IconURL` for the hash URL and `WS_IconPath` for the original relative `.icon` path. Use `WS_IconPath` when caching is disabled or icon retrieval fails and `WS_IconURL` is empty.
- The server reuses an icon for up to one minute when the source file's information is unchanged. When the source is checked again after a Finder icon change, a different PNG gets a new hash.
