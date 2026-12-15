# terraform-provider-calagopus

[Calagopus](https://calagopus.com)のパネルにある管理画面の設定と資源を、Terraformで管理するためのプロバイダーです。パネル1.2.11のAPIを対象にしています。

今扱えるのは次のリソースです。秘密の値に書き込み専用の属性を使うものは、Terraform 1.11以降が必要です。

| 名前 | 扱うもの | データソース |
| --- | --- | --- |
| `calagopus_location` | ロケーション | あり |
| `calagopus_node` | ノード。トークンは下のエフェメラルリソースで読む。`wings_proxy`で、ブラウザからWingsへの接続をパネル経由にできる | あり |
| `calagopus_node_allocations` | ノードの1つのIPにあるポートの集まり | あり（ノードの割り当ての一覧） |
| `calagopus_role` | ロール | あり |
| `calagopus_user` | ユーザー。パスワードは書き込み専用 | あり |
| `calagopus_nest` | Nest | あり |
| `calagopus_egg` | Egg。Eggのファイルか、Eggリポジトリから入れる | あり |
| `calagopus_egg_configuration` | 条件に合うサーバーに、割り当て、起動コマンド、サイドバー、機能の設定を与える規則 | なし |
| `calagopus_egg_repository` | Eggリポジトリ。認証情報は書き込み専用 | あり |
| `calagopus_backup_configuration` | バックアップの設定。S3などの秘密の値は書き込み専用 | なし |
| `calagopus_server` | サーバー。秘密の変数は書き込み専用 | なし |
| `calagopus_oauth_provider` | OAuthプロバイダー。クライアントシークレットは書き込み専用 | なし |
| `calagopus_oauth_provider_mapping` | OAuthでログインしたユーザーにロールなどを与える規則 | なし |
| `calagopus_database_host` | サーバーのデータベースを作るDBサーバー。パスワードは書き込み専用 | なし |
| `calagopus_location_database_host`、`calagopus_node_database_host` | DBサーバーとロケーション、ノードの紐付け | なし |
| `calagopus_mount` | マウント（ホストのディレクトリをサーバーに見せる設定） | あり |
| `calagopus_egg_mount`、`calagopus_node_mount`、`calagopus_server_mount` | マウントとEgg、ノード、サーバーの紐付け | なし |
| `calagopus_system_backup_policy` | システムのバックアップの方針。対象のロケーション、ノード、サーバーも持つ | なし |
| `calagopus_settings` | APIキーで変えられる設定 | なし |
| `calagopus_session_settings` | 管理者のセッションでしか変えられない設定（URL、2FA、メール、ストレージなど） | なし |

次のエフェメラルリソースもあります。読んだ値はplanにもstateにも残りません。Terraform 1.10以降が必要です。

| 名前 | 返すもの |
| --- | --- |
| `calagopus_node_token` | ノードのトークン（`token_id`と`token`） |
| `calagopus_node_configuration` | 新しいWingsに置く最初の`config.yml`と、`calagopus-wings configure --join-data`のコマンド |

`calagopus_settings`と`calagopus_session_settings`は、書いた属性だけを管理します。書かなかった設定は、パネルの値のまま変えません。

各リソースの属性と使い方は[docs](docs/index.md)にあります。

## 使い方

プロバイダーは[Terraform Registry](https://registry.terraform.io/providers/zaemong/calagopus/latest)から入れます。

```hcl
terraform {
  required_providers {
    calagopus = {
      source = "zaemong/calagopus"
    }
  }
}
```

プロバイダーには、パネルのURLとAPIキーを渡します。環境変数`CALAGOPUS_URL`と`CALAGOPUS_API_KEY`でも渡せます。APIキーには、管理するリソースに合った管理の権限（ロケーションなら`locations.*`）が必要です。ロールを管理するときは、ロールに入れる権限もすべてAPIキーに持たせます。パネルは、APIキーが持っていない権限をロールに入れることを許さないためです。APIキーで設定を管理するときは、`settings.read`と`settings.update`の権限が必要です。ノードのURLを変えるときは、`nodes.update`に加えて`nodes.read-token`の権限も必要です。

次の変更には、管理者のセッションが必要です。パネルがAPIキーでは許さないためです。

- `calagopus_session_settings`のすべて
- `calagopus_user`の`admin`、`role_uuid`、`email`、パスワードの変更と、管理者のユーザーの変更
- `calagopus_oauth_provider`の2FAの省略（`login_bypass_two_factor`）、APIキーからの紐付け（`api_linkable`）と、ユーザーの見分け方の変更（`client_id`、URL、`scopes`、`identifier_path`など）

これらの変更をするときは、管理者のユーザーの`username`と`password`も渡します。そのユーザーが2FAを使っているなら、TOTPの秘密の値（base32）を`totp_secret`に渡すと、プロバイダーがコードを作ります。環境変数は`CALAGOPUS_USERNAME`、`CALAGOPUS_PASSWORD`、`CALAGOPUS_TOTP_SECRET`です。Terraformだけが使う管理者のユーザーを作っておくと安全です。

APIキーも渡してあれば、読むときはAPIキーを使い、ログインするのは上の変更をするときだけになります。続けてログインすると、次のTOTPのコードが使えるようになるまで最大30秒ほど待つことがあります。

キャプチャを有効にしたり、パスワードでのログインを止めたりすると、プロバイダーはログインできなくなります。パネルは、キャプチャを1つでも設定すると、パスワードでのログインのたびにキャプチャを求めるためです。キャプチャを使うパネルでは、上の変更をapplyするあいだだけキャプチャを止めてください。

書き方の例は[examples](examples)にあります。

## 手元でビルドしたプロバイダーを使う

手元でビルドしたプロバイダーを試すときは、`dev_overrides`で読み込みます。

```bash
go install .
```

`~/.terraformrc`に次のように書きます。`<GOBIN>`は`go env GOBIN`の値で、空なら`$(go env GOPATH)/bin`です。

```hcl
provider_installation {
  dev_overrides {
    "zaemong/calagopus" = "<GOBIN>"
  }
  direct {}
}
```

## ドキュメント

[docs](docs/index.md)は、スキーマの説明文と`templates`、`examples`から`make generate`で作ります。docsのファイルは直接書き換えず、スキーマの説明文やテンプレート、例を直してから作り直してください。

## テスト

`make test`は、APIクライアントのテストと、偽のパネル（`internal/provider/fake_panel_test.go`）に対するプロバイダーのテストを実行します。パネルはいりませんが、`terraform`のコマンドが必要です。

本物のパネルに対する受け入れテストは、`testenv`の使い捨てのパネルで実行します。Dockerが必要です。`testenv/up.sh`は、2FAを有効にした管理者とAPIキーを作り、プロバイダーの環境変数を`testenv/.env`に書きます。

```bash
testenv/up.sh
```

```bash
set -a; source testenv/.env; set +a; make testacc
```

```bash
docker compose -f testenv/compose.yml down -v
```

`TestAccServer`は、Wingsの代わりに応答するだけの偽のサーバーをこのマシンで動かし、パネルのコンテナから`host.docker.internal`で呼ばせます。Docker Desktopで確かめています。別の名前でこのマシンに届くときは、環境変数`CALAGOPUS_TEST_WINGS_HOST`にその名前を入れます。`TestAccEgg_repository`はGitHubからEggリポジトリを取るので、ネットワークが必要です。

使っているパネルに対しては、受け入れテストを実行しないでください。テストは資源を作って消します。

## リリース

`v0.1.0`のようなタグをpushすると、GitHub Actionsがgoreleaserでビルドと署名をして、GitHubのリリースを作ります。Terraform Registryは、そのリリースをWebhookで受け取って新しいバージョンとして載せます。署名に使うGPGの秘密鍵とパスフレーズは、リポジトリのシークレット`GPG_PRIVATE_KEY`と`PASSPHRASE`に入れておきます。

一度出したバージョンのタグとリリースは、作り直さないでください。Registryがチェックサムの食い違いで受け付けなくなるためです。直すときは新しいバージョンを出します。

## ライセンス

[MPL-2.0](LICENSE)
