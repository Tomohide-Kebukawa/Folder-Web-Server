// object.go
//
// その他のファイルやフォルダーのオブジェクトをまとめて処理
//

package internal

import (
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"regexp"
	"strconv"
	"bytes"		//エイリアス判定用
	"os/exec"	//エイリアス判定用
)


//==============================================================================================================//
// 関数：ResolveFolders
//
// 初期化するためのヘルパー関数
//==============================================================================================================//
func ResolveFolders(folders []string) map[string]string {
	resolved := make(map[string]string)
	for _, folder := range folders {
		absPath, err := filepath.Abs(folder)
		if err != nil {
			log.Printf("フォルダパスの解決に失敗しました %s: %v", folder, err)
			continue
		}
		// ルートフォルダ名をキーとして使用
		resolved[filepath.Base(absPath)] = absPath
	}
	return resolved
}

//==============================================================================================================//
// 関数：isIgnored
//
// 指定されたファイル名が無視リストに含まれているかどうかをチェックします。
//==============================================================================================================//
func isIgnored(name string, ignores []string) (bool, string) {
	if name == "__option__" {
		return true, "オプションファイル"
	}
//	if name == "__option_360VR__" {
//		return true, "オプションファイル"
//	}
	for _, pattern := range ignores {
		if matched, err := regexp.MatchString(pattern, name); err == nil && matched {
			return true, fmt.Sprintf("パターン '%s' に一致しました", pattern)
		}
	}
	if strings.HasPrefix(name, ".") {
		return true, "隠しファイルです"
	}
	return false, ""
}

//==============================================================================================================//
// 関数：HandleObjectRequest
//
// フォルダの内容を一覧表示します。
//==============================================================================================================//
func HandleObjectRequest(resolvedFolders map[string]string, config *ServerConfig, icons *IconCache, indexTmpl *template.Template, folderTmpl *template.Template, err404Tmpl *template.Template) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		requestedPath := getRequestedPath(r)

		// ルートパスの場合
		if requestedPath == "" {
			log.Printf("Object: ルートパスがリクエストされました")
			var entries []WS_FileEntry
			for name := range resolvedFolders {
				entries = append(entries, WS_FileEntry{
//					WS_Name:        name,
//					WS_Link:        name,
					WS_Name:        name,
					WS_Link:		strings.ReplaceAll(url.PathEscape(name), "+", "%20") + "/",
//					WS_IsDirectory: true,
				})
			}
			// フォルダとファイルをそれぞれソート
//			sort.Slice(entries, func(i, j int) bool {
//				return entries[i].WS_Name < entries[j].WS_Name
//			})
			sort.Slice(entries, func(i, j int) bool {
//				return entries[i].WS_Name < entries[j].WS_Name
				return strings.ToLower(entries[i].WS_Name) < strings.ToLower(entries[j].WS_Name)
			})
			data := FolderData{
				WS_Title:		"Web Server",
				WS_Link:		"/",
				WS_ParentPath:	"",
				WS_Objects:		entries,
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := indexTmpl.Execute(w, data); err != nil {
				log.Printf("Object: テンプレートの実行に失敗しました: %v", err)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
			}
			return
		}

		// ルート以外のパス
		var fullPath string
		pathParts := strings.Split(requestedPath, string(os.PathSeparator))
		firstFolder := pathParts[0]
		log.Printf("Object: ルートパス以外のリクエスト処理 リクエストパス: '%s'", requestedPath)

		var queryOption string
		if r.Method == http.MethodGet {
			queryParams := r.URL.Query()
			queryOption = queryParams.Get("option")
		}



		if resolvedPath, ok := resolvedFolders[firstFolder]; ok {
			log.Printf("Object: ルートパス以外のリクエスト処理 ルートパス: '%s'", resolvedPath)
			fullPath = resolvedPath
			if len(pathParts) > 1 {
				subPath := filepath.Join(pathParts[1:]...)
				fullPath = filepath.Join(resolvedPath, subPath)
			}
			

			// 古いタイプのファイルがあったら置換する ///////////////////////////////////
			_, errX := os.Stat(filepath.Join(fullPath,"__option_R2L__"))
			if errX == nil {
				log.Printf("Object: 古いオプションファイルの置換: '%s'", filepath.Join(fullPath,"__option_R2L__"))
				_ = os.Remove(filepath.Join(fullPath,"__option_R2L__"))
				setFileContent (filepath.Join(fullPath,"__option__"), "R2L")
			}
			_, errX = os.Stat(filepath.Join(fullPath,"__option_360VR__"))
			if errX == nil {
				log.Printf("Object: 古いオプションファイルの置換: '%s'", filepath.Join(fullPath,"__option_R2L__"))
				_ = os.Remove(filepath.Join(fullPath,"__option_360VR__"))
				setFileContent (filepath.Join(fullPath,"__option__"), "360VR")
			}
			///////////////////////////////////////////////////////////////////////


			var optionType string
			var optionName string
			if queryOption != "" {
				log.Printf("Object: クエリーリクエスト: '%s'", queryOption)
				optionImageScroll (fullPath, queryOption) 
				fmt.Fprintf(w, "option=%s", queryOption)
				return
			} else {	
				optionType = getFileContent (filepath.Join(fullPath,"__option__"))
				if optionType != "" {
					log.Printf("Object: オプション: %s", optionType)
				}
				
				if optionType == "L2R" {
					optionName = "➡️"
				} else if optionType == "R2L" {
					optionName = "⬅️"
				} else if optionType == "U2D" {
					optionName = "⬇️"
				} else if optionType == "360VR" {
					optionName = "🥽"
				} else {
					optionName = "➡️"
				}
			}

			info, err := os.Stat(fullPath)
			if err != nil || !info.IsDir() {
				isImage := isImageFile(fullPath)
				resolvedAlias, errAlias:= resolveAlias(fullPath) // エイリアスのときはオリジナルのパスが返る
				if isImage {
					w.Header().Set("Cache-Control", "max-age="+strconv.Itoa(max(0, config.Config.Server.ImageMaxAge)))
					props, err := imageProperties(fullPath)
					if err != nil {
						log.Printf("Object: 画像のプロパティ取得に失敗しました: %v", err)
						log.Printf("Object: イメージファイルを直接送信: '%s'", fullPath)
						http.ServeFile(w, r, fullPath)
					}
					var width int
					var height int
					if value, ok := props["pixelWidth"]; ok {
						width, _ = strconv.Atoi(value)
					} else {
						width = 0
					}
					if value, ok := props["pixelHeight"]; ok {
						height, _ = strconv.Atoi(value)
					} else {
						height = 0
					}
					if width > 2000 || height > 2000 {
						workFile, err := imageResize (fullPath, 2000, config)
						if err != nil {
							log.Println("Object: イメージの縮小に失敗:", err)
							log.Printf("Object: イメージファイルの送信: '%s'", fullPath)
							http.ServeFile(w, r, fullPath)
						} else {							
							log.Printf("Object: 縮小イメージファイルの送信: '%s'", fullPath)
							http.ServeFile(w, r, workFile)
							err = os.Remove(workFile)
							if err != nil {
								log.Println("Object: ファイル削除エラー:", err)
							} else {
								log.Println("Object: ファイル削除:", workFile)
							}
						}
					} else {
						log.Printf("Object: イメージファイルの送信: '%s'", fullPath)
						http.ServeFile(w, r, fullPath)
					}
				} else if errAlias == nil {
					// エイリアスファイルのときは、エイリアス先にリダイレクトする
					log.Printf("Object: エイリアスファイルの処理 リクエスト: '%s'", fullPath)
					log.Printf("Object: エイリアスファイルの処理 オリジナル: '%s'", resolvedAlias)
					for _, prefix := range config.Folders {
						if strings.HasPrefix(resolvedAlias, prefix) {
							//エイリアスのオリジナルが公開可能なパスの中にあるとき
							linkPath := resolvedAlias[len(prefix)+1:]+"/" // 一致した部分を削除して返す
							partsRoot	 := strings.Split(resolvedPath, string(os.PathSeparator))
							partsRequest := strings.Split(fullPath, string(os.PathSeparator))
							linkPath = strings.Repeat("../", len(partsRequest) -len(partsRoot) -1 ) + linkPath // 有効なフォルダー階層の分だけ../に戻るようにする（もうちょっとなんとかしたいけど…）
							log.Printf("Object: エイリアスファイルの処理 リダイレクト: '%s'", linkPath)
							http.Redirect(w, r, linkPath, http.StatusSeeOther) // 301リダイレクトする
							return 
						}
					}
					// 公開されていないフォルダーへのエイリアスはダウンロードも許さない
					log.Printf("Object: エイリアスファイルのためダウンロードできません: '%s' %v", fullPath, err)
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.WriteHeader(http.StatusInternalServerError)
					err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
					return
				} else {
					log.Printf("Object: ファイルの送信: '%s'", fullPath)
					http.ServeFile(w, r, fullPath)
				}
				return
			}
			
			// フォルダの内容を読み込み
			entries, err := os.ReadDir(fullPath)
			if err != nil {
				log.Printf("Object: フォルダの読み込みに失敗しました: '%s' %v", fullPath, err)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
				return
			}

			// フォルダとファイルのリストを組み立てる
			var fileList	[]WS_FileEntry
			var dirList		[]WS_FileEntry
			for _, entry := range entries {
				ignored, reason := isIgnored(entry.Name(), config.Ignores)
				if ignored {
					log.Printf("Object: 除外パス: '%s' (Reason: %s)", filepath.Join(fullPath, entry.Name()), reason)
					continue
				}
				
				info, _ := entry.Info()
				isDir := entry.IsDir()
				
				// フォルダとファイルに分けて処理
				if isDir {
					dirList = append(dirList, WS_FileEntry{
						WS_Name:        entry.Name(),
//						WS_Link:		strings.ReplaceAll(url.PathEscape(entry.Name()), "+", "%20") + "/",
						WS_Link:		url.PathEscape(entry.Name()) + "/",
						WS_LastMod:     info.ModTime().Format("2006-01-02 15:04:05"),
						WS_IsDirectory: true,
//						WS_IconPath:	template.URL(strings.ReplaceAll(url.PathEscape(entry.Name()), "+", "%20") + ".icon"),
						WS_IconPath:	template.URL(url.PathEscape(entry.Name()) + ".icon"),
					})
				} else {
					// 映画と画像を検出
					isMovie := IsMovieFile(entry.Name())
					isImage := isImageFile(filepath.Join(fullPath, entry.Name()))
					
					fileList = append(fileList, WS_FileEntry{
						WS_Name:        entry.Name(),
						WS_Link:        getEntryPath(r.URL.Path, entry.Name(), isMovie, isImage),
//						WS_Size:        formatSize(info.Size()),
						WS_LastMod:     info.ModTime().Format("2006-01-02 15:04:05"),
						WS_IsDirectory: false,
						WS_IsMovie:     isMovie,
						WS_IsImage:     isImage,
						WS_IconPath:	template.URL(url.PathEscape(entry.Name()) + ".icon"),
					})
				}
			}
			
			// フォルダのリストとファイルのリストを結合
			var combinedList []WS_FileEntry
			combinedList = append(combinedList, dirList...)
			combinedList = append(combinedList, fileList...)
			// 相対URLなら、リバースプロキシが付けた公開パスの接頭辞を保持できる。
			iconURLPrefix := strings.Repeat("../", strings.Count(strings.TrimPrefix(r.URL.Path, "/"), "/"))
			icons.populateFolderIconURLs(r.Context(), fullPath, iconURLPrefix, combinedList)

			// フォルダとファイルをまとめてソート
			sort.Slice(combinedList, func(i, j int) bool {
				return strings.ToLower(combinedList[i].WS_Name) < strings.ToLower(combinedList[j].WS_Name) //大文字小文字の区別なし
			})

			// 親フォルダのパスを生成
			parentPath := ""
			if r.URL.Path != "/" {
				parentPath = filepath.Dir(r.URL.Path)
				if parentPath == "." {
					parentPath = "/"
				} else {
					parentPath += "/"
				}
			}

			// テンプレートで利用する変数をまとめる
			data := FolderData{
				WS_Title:		filepath.Base(fullPath),
				WS_Link:		r.URL.Path,
				WS_ParentPath:	parentPath,
				WS_Objects:		combinedList,
				WS_OptionType:	optionType,
				WS_OptionName:	optionName,
			}

			//テンプレートでリスト表示
			log.Printf("フォルダーのリストを表示 '%s'", fullPath)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if err := folderTmpl.Execute(w, data); err != nil {
				log.Printf("テンプレートの実行に失敗しました: %v", err)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
			}
		} else {
			// 許可されたルートフォルダ以外のパス
			log.Printf("許可されたルートフォルダ以外のパス: '%s'", requestedPath)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			err404Tmpl.Execute(w, NotFoundData{WS_Link: r.URL.Path})
		}
	}
}

//==============================================================================================================//
// 関数：formatSize
//
// 渡されたバイト単位のサイズを人間が読みやすい文字列に変換します。
//==============================================================================================================//
func formatSize(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	if size < 1024*1024 {
		return fmt.Sprintf("%.2f KB", float64(size)/1024)
	}
	if size < 1024*1024*1024 {
		return fmt.Sprintf("%.2f MB", float64(size)/1024/1024)
	}
	return fmt.Sprintf("%.2f GB", float64(size)/1024/1024/1024)
}

// getEntryPathは、ファイルの種類に応じて適切なパスを返します。
func getEntryPath(basePath, entryName string, isMovie, isImage bool) string {

	// 拡張子を追加する前にURLエンコード
//	encodedEntryName := strings.ReplaceAll(url.PathEscape(entryName), "+", "%20")
	encodedEntryName := url.PathEscape(entryName)

	if isMovie {
		return encodedEntryName + ".movie.html"
	}
	if isImage {
		return encodedEntryName + ".image.html"
	}
	return encodedEntryName
}

// エイリアス情報の取り出し
func resolveAlias(path string) (string, error) {

	log.Printf("Object: エイリアスファイルパス: '%s'", path)

	cmd := exec.Command("./Libraries/resolveAlias", path) //自作コマンド
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run() //実行
	
	if err != nil {
		log.Printf("Object: エイリアス解決エラー: %s", strings.TrimSpace(stderr.String()))
		return "", fmt.Errorf("Object: Error: %s", strings.TrimSpace(stderr.String()))
	}
	originPath := strings.TrimSpace(stdout.String())

	log.Printf("Object: エイリアス解決パス: '%s'", originPath)
	return originPath, nil
}

// オプションのリクエストを処理する
func optionImageScroll (folderPath string, option string) {

	log.Printf("Object: Rest request: option='%s' path='%s' ", option, folderPath)
	
	// オプションファイルを設定する
	filePath := filepath.Join(folderPath,"__option__")
	if option == "L2R" {
		_, err := os.Stat(filePath)
		if err == nil {
			err = os.Remove(filePath)
			if err != nil {
				// 削除中にエラーが発生した場合
				log.Printf("ファイルの削除中にエラーが発生しました: %v", err)
				return
			}
		}
	} else {
		setFileContent (filePath, option)
	}
	return

}

//==============================================================================================================//
// 関数：setFileContent
//
//	ファイルに渡された内容を書き込む。
//	ファイルが無いときは、ファイルを作成してから書き込む。
//==============================================================================================================//
func setFileContent (filePath string, contentText string) {

	// 書き込む内容をバイトスライスに変換
	data := []byte(contentText)

	// os.WriteFileは、ファイルが存在すれば内容を上書きし、
	// 存在しなければ指定されたパーミッション(0666)で新規作成する（読み込み：4、書き込み：2、実行：1）
	err := os.WriteFile(filePath, data, 0666)
	if err != nil {
		log.Printf("Object: ファイルの書き込み中にエラーが発生しました: %v\n", err)
		return
	}

	// 処理結果の確認 (ファイルが存在したか新規作成されたかに関わらず成功)
	log.Printf("Object: ファイル '%s' の内容が正常にセットされました。\n", filePath)

	// 新規作成されたか上書きされたかを区別したい場合は、os.Statで事前に確認が必要です。
	// ただし、単に内容を「セット」したい場合はos.WriteFileだけで十分です。
}


//==============================================================================================================//
// 関数：getFileContent
//
//	ファイルの内容を読み込んで返す。
//	ファイルが無いときは "" を返す
//==============================================================================================================//
func getFileContent (filePath string) (string) {

	// ファイル全体を読み込む
	contentText, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	} else {
		return string(contentText)
	}

}
