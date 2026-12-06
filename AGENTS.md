# プロジェクトの作業ルール

このファイルのルールは、プロジェクト全体に適用する。

## プロジェクト概要

フォルダー内のファイルをWebブラウザーで閲覧するためのWebサーバー。
ブラウザーで表示できる形式のファイルはブラウザー上で表示する。
特に画像は、スクロールで次々に閲覧できる。

## フォルダー構成

- `Project_go/`：Webサーバー本体のGoソースコード。
- `Project_swift/`：Webサーバーから利用する、macOS環境に特化したCLIのソースコード。
- `ServerSample/`：ビルド済みの実行ファイルなどを配置するフォルダー。

## 修正・ビルドの方針

- 特に指示がない限り、修正は目的を達成するために必要な最小限にとどめる。無関係なリファクタリングや整形、構成変更は行わない。
- ビルドを行った場合は、必要に応じて `ServerSample/` 内の対応する実行ファイルなどの成果物を更新する。
- ビルドする実行ファイルのターゲットはmacOSとし、Intel（x86_64）とApple Silicon（arm64）の両方で動作するようにする。
- 既存のユーザーの変更を保持し、依頼と無関係な変更を上書き・取り消ししない。

## 本番配置時の macOS コード署名

- `/Library/WebServer/WebFolderServer` へ本番配置する場合は、ビルド用フォルダーの `deploy-folder-server.sh` を通常ユーザーで実行する。Apple の Developer ID Application 証明書を使用し、現行の Team ID `G2AQX2Y9WG` を維持する。証明書を更新する場合も同じチームの証明書を選ぶ。証明書が複数ある場合は `CODESIGN_IDENTITY` に該当する証明書の SHA-1 を指定する。署名に失敗した場合は配置を中止する。ad hoc 署名はローカルビルドに限る。
- 外部ボリュームのアクセス許可を更新後も引き継げるよう、以下の署名識別子を維持する。Team ID や識別子の変更はユーザーの明示的な指示がある場合に限る。

  | 署名対象 | 署名識別子 |
  | --- | --- |
  | `FolderWebSarver` | `home.server.folderwebsarver` |
  | `Libraries/getIcon` | `home.server.folder.getIcon` |
  | `Libraries/resolveAlias` | `home.server.folder.resolveAlias` |
  | `Libraries/getIcon Login Item.app` | `home.server.folder.getIcon.login-item` |

- 一時コピーに `--options runtime --timestamp` を付けて署名し、各対象を `codesign --verify --strict --all-architectures` で検証する。本番への差し替えと `home.server.folder.plist` の再起動は、全対象の検証に成功してから行う。サーバーの指定要件は `codesign -dr -` で確認する。
- 署名手順や配置スクリプトを変更したときは、`./deploy-folder-server.sh --check` で本番に触れずに署名と検証を行う。
- コード署名は macOS のアクセス許可を引き継ぐための識別に使われる。初回にリムーバブルボリュームの確認が表示された場合は、macOS のダイアログで「許可」を選択する。
- `deploy-folder-server.sh` は Web サーバーを再起動する。本番の `Libraries/getIcon` を差し替えたら、使用中の GUI 側のヘルパーも起動し直す。LaunchAgent を使用している場合は、GUI にログインしている運用ユーザーのターミナルで `launchctl kickstart -k "gui/$(id -u)/home.server.folder.getIcon"` を実行する。ログイン項目アプリを使用している場合は、実際に起動されるアプリのコピーを署名済みの更新版に差し替え、起動し直す。
- LaunchAgent の再起動後は、`launchctl print "gui/$(id -u)/home.server.folder.getIcon"` で状態と PID を確認する。`lsof -a -p <PID> -d txt` で表示される `getIcon` のパスと inode が、`stat -f '%i %N' /Library/WebServer/WebFolderServer/Libraries/getIcon` で確認した配置済みファイルと一致することを確認する。
- サーバーのアイコンキャッシュの有効期限（現行は1分）を過ぎてから本番の外部ボリュームの一覧を再読み込みし、通常のフォルダーに赤いマイナスが付かず、カスタムアイコンも表示されることを確認する。赤いマイナスが残る場合は、`getIcon` の macOS ログのアクセス拒否と、使用中のヘルパーのリムーバブルボリュームへのアクセス許可を確認する。Quick Look はアクセス拒否を示す印が付いた PNG も成功として返すため、HTTP 200 に加えて実際の画像を確認する。
