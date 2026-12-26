#!/usr/bin/env bash
# review エージェントに渡すプロンプトを標準出力に書く。
# 使い方: ai-review-prompt.sh <PR 番号>（GH_TOKEN と GH_REPO、または gh の認証済み環境が必要）
# コメントは github-actions と、OWNER / MEMBER / COLLABORATOR が書いたものだけを含める（ADR-0060）。
# gh pr view（GraphQL）では、GITHUB_TOKEN で投稿したコメントの login は `[bot]` が付かない github-actions になる。
set -euo pipefail

gh pr view "$1" --json title,body,author,baseRefName,headRefName,comments --jq '
  "この Pull Request をレビューする。",
  "",
  "<pull_request>",
  "Title: \(.title)",
  "Author: \(.author.login)",
  "Base Branch: \(.baseRefName)",
  "Head Branch: \(.headRefName)",
  "Body:",
  .body,
  "</pull_request>",
  "",
  "<pull_request_comments>",
  (.comments[]
    | select(.author.login == "github-actions"
        or (.authorAssociation | IN("OWNER", "MEMBER", "COLLABORATOR")))
    | "- \(.author.login) at \(.createdAt):\n\(.body)"),
  "</pull_request_comments>"
'
