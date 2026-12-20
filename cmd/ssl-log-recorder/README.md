# ssl-log-recorder

引数なしで起動すると、[公式のSSLゲームログ v1](https://ssl.robocup.org/game-logs/)（`.log.gz`）と、CM4の生フィードバック（`.feedback`）を別々に録画します。外部に配布するのは `.log.gz` だけです。帰還を受信しない場合は `ssl-log-recorder -feedback-enabled=false` で公式ログだけを録画します。

## Crane用Dockerイメージ

Craneでは IBIS 版 `ghcr.io/ibis-ssl/ssl-log-recorder:latest` を使います。上流の `robocupssl/ssl-log-recorder` を pull しても、この fork の変更は入りません。

```sh
docker pull ghcr.io/ibis-ssl/ssl-log-recorder:latest
docker run --rm ghcr.io/ibis-ssl/ssl-log-recorder:latest -h
```

`latest` は `master` の変更を検証してから更新します。Linux/amd64 と Linux/arm64 が対象です。特定の版を使うには `sha-<40桁のコミットSHA>`、同一のイメージ内容に固定するには pull 時に表示される `@sha256:…` を指定します。pull だけでは起動中のコンテナは変わらないので、録画を正常終了してから新しいイメージで再作成してください。

PR で行うのはビルドと録画の確認だけです。初回配布はこの設定の `master` への取り込み後です。GHCR は新規パッケージが既定で非公開なので、匿名 pull には公開設定が必要です。非公開で使う場合は読み取り権限のあるアカウントでログインしてください。

イメージの標準コマンドはレコーダー、保存先は `/data`（UID 1000 が書き込めるボリューム）です。コンテナのネットワークから必要なマルチキャストを受信できるようにします。標準のCM4配信先を使う場合、設定ファイルのマウントは不要です。配信先を変更する場合だけ、設定ファイルを読み取り専用でマウントして `-feedback-config` にそのパスを渡します。

## 帰還の受信先を変更する

引数なし、または `-feedback-config=` の場合は[組み込みの標準設定](feedback.example.json)を使用します。別の配信先に切り替えるときは、このファイルをコピーして `base_address` を変更します。機体番号や個々のアドレスは指定しません。

```sh
ssl-log-recorder -feedback-config ./feedback.json
```

[現行のCM4配信表](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/common/system_overview.md)の `robot feedback` を受け取ります。Duckの帰還付き追跡パケット用ではありません。

| 設定 | 意味 |
|---|---|
| `base_address` | 機体番号0に相当するIPv4マルチキャストとUDPポート。例：`224.5.20.100:50100` |
| `format` | 省略時は `cm4.raw`。入力の種類も分からない場合は `unknown` |
| `version` | 生帰還の形式が既知なら `1.0` など。版不明なら省略 |

起動時に、現行仕様の全11経路（0〜10）を受信できるようにします。各経路の宛先は基準アドレスの最後のオクテットとUDPポートに番号を足したものです。例では `.100:50100` から `.110:50110`。実際に届いたデータだけを保存するため、未稼働の機体は記録に現れません。試合途中に10番機などが加わった場合も、最初に届いたデータから記録します。

全11経路がIPv4末尾・UDPポートの範囲に収まらない基準値、公式入力と重なるポートは起動時に拒否します。各入口は `cm4-feed-0` などの別々の入力元IDで保存し、パケットのチーム色・機体番号・時刻は推測しません。

- 同じディレクトリに、同じ日時名の `.log.gz` と `.feedback` ができます。**外部に渡すのは `.log.gz` だけ**です。保存先は `-output-dir`（既定は現在のディレクトリ）。受信ネットワークを選ぶ場合は `-interface` を指定します。
- 正常終了は Ctrl+C または SIGTERM。受信済みデータを書き終えてから完了名を公開します。途中のファイルは `.partial` のままです。上書き防止のため、保存先は同一ディレクトリ内のハードリンクに対応している必要があります。
- 公式入力が一系統だけ一時的に使えないときは、それを再試行しながら他の系統を録画します。標準設定の帰還入力が使えないときも、その入口に警告を出して再試行し、他の入口と公式ログの録画を続けます。帰還を明示設定した場合は、設定・受信ソケットのエラーを起動時に報告します。

診断・互換用途では `-feedback-address`、または `-feedback-input 入力元ID=アドレス:ポート` の反復指定も使えます。これらと `-feedback-source`・`-feedback-format`・`-feedback-version` は `-feedback-config` と併用できません。全オプションは `ssl-log-recorder -h`、保存形式の詳細は[公式試合ログと機体フィードバックログ](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/pc/match_feedback_log.md)を参照してください。
