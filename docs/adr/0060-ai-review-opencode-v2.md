# ADR-0060: AI レビューは OpenCode v2 の CLI をワークフローから直接実行する

- ステータス: Accepted
- 日付: 2026-12-27
- 関連: #339, #228

## コンテキストと課題

AI レビューは公式 Action `anomalyco/opencode/github` で動かしていた。Action は OpenCode 本体の版を指定せずに入れるため v2 が入るようになり、v2 には Action が呼ぶ `opencode github run` が無い。公式 Action は廃止された（anomalyco/opencode#59032）。

## 決定

版を固定した OpenCode v2 の `opencode run --standalone` をワークフローから実行し、PR 情報の受け渡しとコメントの投稿はワークフロー側で行う。

- 本体の版は `opencode-review.yml` で固定する
- エージェントを動かすジョブは読み取り権限だけにし、コメントの投稿は別ジョブにする
- プロンプトに含める PR コメントは、`github-actions` と OWNER / MEMBER / COLLABORATOR のものに限る

## 理由

- 公式の代替手段が `opencode run` の直接実行である
- 版を固定すれば、本体の更新で突然失敗しない
- エージェントはシェルを実行できるため、書き込み権限のあるトークンと同じジョブに置かない
- 公開リポジトリでは誰でもコメントできるため、エージェントへの指示の混入を減らす

## 影響（結果）

### 良い影響
- サポートされている v2 で動く
- エージェントから `GITHUB_TOKEN` の書き込み権限が外れる

### トレードオフ・制約
- プロンプトの組み立てと投稿を自分たちで保守する
- プロンプトの組み立ては `gh pr view`（GraphQL）に依存する。bot のコメントの login は `[bot]` が付かない `github-actions` になる（REST では `github-actions[bot]`）
- 版の更新は手動になる
- `/opencode` などのメンションでの起動は対象外（使っていない）
- エージェントのジョブには `OPENCODE_API_KEY` が残る
- `review.md` の `temperature` は v2 ではモデルに送られない

## 検討した代替案

- **v1 の版に固定する**: 変更は小さいが、廃止された Action と v1 に依存し続ける
- **コミュニティ製の Action を使う**: 第三者のコードにシークレットと権限を渡すことになる
