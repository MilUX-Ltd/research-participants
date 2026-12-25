#!/bin/bash
# Creates the GitHub project board, or brings it up to date with the issues.
# Boards belong to the organisation, so a person runs this with their own login:
#   gh auth refresh -s project && bin/board.sh
# It is safe to run again. The "stage:" label on each issue decides its column.
set -euo pipefail
owner=MilUX-Ltd
repo=research-participants
title="Research Participants"
stages="Options,Committed,Specify,Ready to build,Build,Ready for UAT,UAT,Done"

number=$(gh project list --owner "$owner" --format json --jq ".projects[] | select(.title==\"$title\") | .number" | head -1)
if [ -z "$number" ]; then
  number=$(gh project create --owner "$owner" --title "$title" --format json --jq .number)
  gh project field-create "$number" --owner "$owner" --name Stage --data-type SINGLE_SELECT --single-select-options "$stages"
  gh project link "$number" --owner "$owner" --repo "$owner/$repo"
fi
project=$(gh project view "$number" --owner "$owner" --format json --jq .id)
field=$(gh project field-list "$number" --owner "$owner" --format json --jq '.fields[] | select(.name=="Stage") | .id')

gh issue list --repo "$owner/$repo" --state all --limit 500 --json url,labels \
  --jq '.[] | [.url, ([.labels[].name | select(startswith("stage: "))][0] // "stage: options")] | @tsv' |
while IFS=$'\t' read -r url label; do
  stage=${label#stage: }
  option=$(gh project field-list "$number" --owner "$owner" --format json \
    --jq ".fields[] | select(.name==\"Stage\") | .options[] | select((.name|ascii_downcase)==(\"$stage\"|ascii_downcase)) | .id")
  item=$(gh project item-add "$number" --owner "$owner" --url "$url" --format json --jq .id)
  gh project item-edit --id "$item" --project-id "$project" --field-id "$field" --single-select-option-id "$option" >/dev/null
  echo "$stage: $url"
done
gh project view "$number" --owner "$owner" --format json --jq '"Board: " + .url'
echo "In the board, choose View, Board, and set the column field to Stage."
