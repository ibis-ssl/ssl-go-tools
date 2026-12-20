# ssl-log-recorder

引数なしでは、従来どおり公式の[SSLゲームログ v1](https://ssl.robocup.org/game-logs/)だけを録画します。

## 機体の生フィードバックも録画する

[設定例](feedback.example.json)をコピーし、録画する機体を `robot_numbers` に記載します。起動するたびに個々のアドレスを指定する必要はありません。

```sh
ssl-log-recorder -feedback-config ./feedback.json
```

[現行のCM4配信表](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/common/system_overview.md)の `robot feedback` を受け取ります。Duckの帰還付き追跡パケット用ではありません。

| 設定 | 意味 |
|---|---|
| `base_address` | 機体番号0に相当するIPv4マルチキャストとUDPポート。例：`224.5.20.100:50100` |
| `robot_numbers` | 録画する機体番号。例の `[0, 1, 10]` は末尾 `.100/.101/.110`、ポート `50100/50101/50110` に対応 |
| `format` | 省略時は `cm4.raw`。入力の種類も分からない場合は `unknown` |
| `version` | 生帰還の形式が既知なら `1.0` など。版不明なら省略 |

各番号を基準アドレスの最後のオクテットと基準ポートに足します。負の番号・重複、オクテット255・ポート65535を超える番号、公式入力と重なるポートは起動前に拒否します。各入口は `cm4-feed-0` などの別々の入力元IDで保存し、パケットのチーム色・機体番号・時刻は推測しません。

- 同じディレクトリに、同じ日時名の `.log.gz` と `.feedback` ができます。**外部に渡すのは `.log.gz` だけ**です。保存先は `-output-dir`（既定は現在のディレクトリ）。受信ネットワークを選ぶ場合は `-interface` を指定します。
- 正常終了は Ctrl+C または SIGTERM。受信済みデータを書き終えてから完了名を公開します。途中のファイルは `.partial` のままです。上書き防止のため、保存先は同一ディレクトリ内のハードリンクに対応している必要があります。
- 公式入力が一系統だけ一時的に使えないときは、それを再試行しながら他の系統を録画します。帰還の記録が途中で失敗した場合も公式ログの録画は継続します。

診断・互換用途では `-feedback-address`、または `-feedback-input 入力元ID=アドレス:ポート` の反復指定も使えます。これらと `-feedback-source`・`-feedback-format`・`-feedback-version` は `-feedback-config` と併用できません。全オプションは `ssl-log-recorder -h`、保存形式の詳細は[公式試合ログと機体フィードバックログ](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/pc/match_feedback_log.md)を参照してください。
