# ssl-log-recorder

引数なしで起動すると、[公式のSSLゲームログ v1](https://ssl.robocup.org/game-logs/)（`.log.gz`）と、CM4の生フィードバック（`.feedback`）を別々に録画します。配布するのは `.log.gz` だけです。

> **注意**: 設定なしで起動すると、実機の `192.168.20.100〜110` の UDP 12360 へ購読パケットを送ります（5秒のリース）。実機LANに接続していない環境や、実機へ送りたくない環境では `-feedback-enabled=false`（または `SSL_LOG_RECORDER_FEEDBACK_ENABLED=false`）を指定するか、`-feedback-config` で宛先を変えてください。

## Crane用Dockerイメージ

Craneでは IBIS 版 `ghcr.io/ibis-ssl/ssl-log-recorder:latest` を使います。上流の `robocupssl/ssl-log-recorder` を pull しても、この fork の変更は入りません。

```sh
docker pull ghcr.io/ibis-ssl/ssl-log-recorder:latest
docker run --rm ghcr.io/ibis-ssl/ssl-log-recorder:latest -h
```

`latest` は `master` の変更を検証してから更新します。Linux/amd64 と Linux/arm64 が対象です。特定の版を使うには `sha-<40桁のコミットSHA>`、同一のイメージ内容に固定するには pull 時に表示される `@sha256:…` を指定します。pull だけでは起動中のコンテナは変わらないので、録画を正常終了してから新しいイメージで再作成してください。

PR で行うのはビルドと録画の確認だけです。初回配布はこの設定の `master` への取り込み後です。GHCR は新規パッケージが既定で非公開なので、匿名 pull には公開設定が必要です。非公開で使う場合は読み取り権限のあるアカウントでログインしてください。

イメージの標準コマンドはレコーダー、保存先は `/data`（UID 1000 が書き込めるボリューム）です。コンテナのネットワークから必要なマルチキャストを受信できるようにします。実機の標準配信先を使う場合、設定ファイルは不要です。帰還の配信先を変更するときだけ、設定ファイルを読み取り専用でマウントして `-feedback-config` にそのパスを渡します。

## 起動方法

| 目的 | 起動例 |
|---|---|
| 実機の公式ログとCM4帰還 | `ssl-log-recorder` |
| cm4-simの公式ログと帰還 | `ssl-log-recorder -feedback-config ./feedback.sim.json`（[設定例](feedback.sim.json)） |
| CM4のアドレスを変更 | [標準設定](feedback.default.json)をコピーし、`ssl-log-recorder -feedback-config ./feedback.json` |
| 従来のマルチキャスト配信を受信 | [旧配信用設定](feedback.example.json)を `-feedback-config` に渡す |
| 公式ログだけ録画 | `ssl-log-recorder -feedback-enabled=false`。引数を渡せない起動元では環境変数 `SSL_LOG_RECORDER_FEEDBACK_ENABLED=false` |

[現行CM4の購読仕様](https://github.com/ibis-ssl/specs/blob/3bd3a7c0925095bf857b04f88bbc45925a2de122/common/feedback_subscription.md)に従い、レコーダー自身が機体0〜10の `192.168.20.(100+N):12360` に購読を送ります。各機体の帰還は、Craneのソケットではなくレコーダー自身の一時UDPポートに届きます。機体番号を入力する必要はありません。購読は1秒ごとに更新し、停止後は解除または5秒で期限切れとなります。機体がいないときや経路が一時的に使えないときも公式ログの録画は継続します。

設定の省略と `-feedback-config=` は同じです。空でないパスや手動入力は既定の購読に**追加せず、置き換えます**。録画を無効にしたときは、設定ファイルをマウントしたままでも読み込みません。有効時に読み込めない設定や無効な値はエラーです。CLIの `-feedback-enabled` は環境変数より優先します。

| JSON設定 | 意味 |
|---|---|
| `transport` | `subscribe` はCM4に購読を送信。`subscribe_sim` は同一ホストのcm4-simを購読。省略は従来どおりマルチキャスト待受。 |
| `base_address` | 0番機のIPv4とUDPポート。`subscribe` はIP末尾だけ、`subscribe_sim` はループバックIPを固定してポートだけ（標準は12360〜12370）、マルチキャストはIP末尾とポートの両方に0〜10を加えます。 |
| `format` / `version` | 形式は省略時 `cm4.raw`、不明なら `unknown`。生帰還の版が分かる場合だけ `version` を指定します。 |

同じディレクトリに同じ日時名の `.log.gz` と `.feedback` を作り、受信時刻で同期します。受信したデータだけを `cm4-feed-0` などの入力元IDで記録し、チーム色や機体番号をデータから推測しません。保存先は `-output-dir`（既定は現在のディレクトリ）、受信インターフェースは `-interface` で変更できます。正常終了は Ctrl+C または SIGTERM。終了前のファイルは `.partial` のままです。保存先は同一ディレクトリ内のハードリンクに対応している必要があります。

受動入力を個別に指定するには `-feedback-address`、または `-feedback-input 入力元ID=アドレス:ポート` の反復指定を使えます。これらと `-feedback-source`・`-feedback-format`・`-feedback-version` は空でない `-feedback-config` と併用できません。全オプションは `ssl-log-recorder -h`、保存形式は[公式試合ログと機体フィードバックログ](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/pc/match_feedback_log.md)を参照してください。
