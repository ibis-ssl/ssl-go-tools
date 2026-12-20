# ssl-log-recorder

従来どおり公式の[SSLゲームログ v1](https://ssl.robocup.org/game-logs/)を録画します。引数なしでは公式ログだけを作ります。

## 機体の生フィードバックも録画する

CM4がすでに配信している**共通生帰還**のUDP宛先を一つ指定します。以下の変数には実際のマルチキャストアドレスとポートを設定してください。Duckの帰還付き追跡パケットの宛先ではありません。

```sh
ssl-log-recorder -feedback-address "$CM4_RAW_ADDRESS" -feedback-source cm4 -feedback-version 1.0
```

- 同じディレクトリに、同じ日時名の `.log.gz` と `.feedback` ができます。**外部に渡すのは `.log.gz` だけ**です。保存先は `-output-dir`（既定は現在のディレクトリ）。
- フィードバックと公式入力には別のポートが必要です。帰還は単一受信口で取り込みます。ネットワークを選ぶ場合は `-interface` にインターフェース名を指定します。
- 生帰還の仕様が不明なら `-feedback-version` を省略し、入力の形式も不明なら `-feedback-format unknown` を指定します。パケットの長さや内容から版や機体を推測しません。
- 正常終了は Ctrl+C または SIGTERM。受信済みデータを書き終えてから完了名を公開します。途中のファイルは `.partial` のままです。保存先には同一ディレクトリ内のハードリンクをサポートするファイルシステムが必要です。同名を上書きせず、既存の共通名には連番を付けます。
- 帰還の記録が途中で失敗した場合も公式ログの記録は継続します。終了時のエラーと `.partial` の有無を確認してください。

全オプションは `ssl-log-recorder -h`、形式の詳細は[公式試合ログと機体フィードバックログ](https://github.com/ibis-ssl/specs/blob/94c6aa0cc70647dae06b441d6712385449446a06/pc/match_feedback_log.md)を参照してください。
