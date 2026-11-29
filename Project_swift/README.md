# Mac用ライブラリ

## getIcon

ファイルやフォルダーのアイコンを Base64 でエンコードされた PNG で返します。第2引数でサイズを指定できます。

```sh
getIcon /folder/file.path
getIcon -u tomohide /folder/file.path 32
```

`-u` を指定すると、対象ユーザーの GUI ログインセッションで動くバックグラウンドアプリまたは LaunchAgent にアイコン取得を依頼します。指定するアカウントは `getIcon` の実行ユーザーと同じにしてください。ログアウト中やアイコン取得に応答がない場合は、ファイルの種類に対応する標準アイコンを返します。

### システム設定でログイン時に起動する

1. `ServerSample/Libraries/getIcon Login Item.app` を Mac の「アプリケーション」フォルダなど、今後も使う場所にコピーします。
2. アイコンを取得するユーザーで「システム設定」→「一般」→「ログイン項目と機能拡張」を開き、「ログイン時に開く」にアプリを追加します。
3. 今すぐ使う場合は、Finder でアプリを開きます。バックグラウンドで動作します。

既に以下の LaunchAgent を登録している場合は、切り替え前に停止し、plist を `~/Library/LaunchAgents` から外してください。アプリと LaunchAgent は同じソケットを使います。

### LaunchAgent の設定

`ServerSample/Libraries/getIcon` をサーバーの配置先にコピーします。次のコマンドは配置先が `/Library/WebServer/WebFolderServer` の場合の例です。アイコンを取得するユーザーで GUI にログインし、リポジトリのルートから実行します。

```sh
geticon="/Library/WebServer/WebFolderServer/Libraries/getIcon"
agent="$HOME/Library/LaunchAgents/home.server.folder.getIcon.plist"
mkdir -p "$HOME/Library/LaunchAgents"
cp ServerSample/Libraries/home.server.folder.getIcon.plist "$agent"
plutil -replace Program -string "$geticon" "$agent"
launchctl bootstrap "gui/$(id -u)" "$agent"
```

### Go サーバー側の設定

公開先が外部ボリュームなどにある場合は、ログイン項目のアプリまたは LaunchAgent の `getIcon` にも macOS のアクセス許可が必要です。対象にアクセスできない場合は標準アイコンが返ります。

`ServerSample/Libraries/getIcon` をサーバーの配置先の `Libraries/getIcon` として置きます。サーバーの LaunchDaemon の `EnvironmentVariables` に `GETICON_USER` を追加し、LaunchDaemon を再読み込みします。値には LaunchDaemon の `UserName` と同じユーザー名を指定します。CLI の `-u` を指定した場合は、その値が優先されます。

```xml
<key>EnvironmentVariables</key>
<dict>
    <key>GETICON_USER</key>
    <string>tomohide</string>
</dict>
```

## resolveAlias

エイリアスのパスを渡すとオリジナルのパスを返すCLIライブラリ
