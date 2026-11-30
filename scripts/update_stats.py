#!/usr/bin/env python3
"""Update GitHub stats (Repos, Commits, Pull Requests, Followers) in assets/neofetch.svg."""

import datetime
import html
import json
import os
import re
import sys
import urllib.request

SVG_PATH = os.path.join(os.path.dirname(__file__), "..", "assets", "neofetch.svg")
USERNAME = os.environ.get("GH_USERNAME", "ruancosta07")
TOKEN = os.environ.get("GH_STATS_TOKEN") or os.environ.get("GITHUB_TOKEN")


def gql(query: str) -> dict:
    if not TOKEN:
        raise RuntimeError("Missing GH_STATS_TOKEN or GITHUB_TOKEN")
    req = urllib.request.Request(
        "https://api.github.com/graphql",
        data=json.dumps({"query": query}).encode("utf-8"),
        headers={
            "Authorization": f"Bearer {TOKEN}",
            "Content-Type": "application/json",
            "User-Agent": "ruancosta07-profile-updater",
        },
        method="POST",
    )
    with urllib.request.urlopen(req, timeout=20) as resp:
        data = json.loads(resp.read().decode("utf-8"))
    if "errors" in data:
        raise RuntimeError(f"GraphQL errors: {data['errors']}")
    return data["data"]


def fetch_stats() -> dict:
    # Use viewer when PAT belongs to the user (captures private repos, commits & PRs),
    # otherwise fall back to public user query.
    try:
        base = gql(
            """
            {
              viewer {
                login
                createdAt
                followers { totalCount }
                repositories(ownerAffiliations: OWNER) { totalCount }
                pullRequests { totalCount }
              }
            }
            """
        )["viewer"]
        use_viewer = base["login"].lower() == USERNAME.lower()
    except Exception:
        use_viewer = False

    if not use_viewer:
        base = gql(
            f"""
            {{
              user(login: "{USERNAME}") {{
                login
                createdAt
                followers {{ totalCount }}
                repositories(ownerAffiliations: OWNER) {{ totalCount }}
                pullRequests {{ totalCount }}
              }}
            }}
            """
        )["user"]

    start_year = int(base["createdAt"][:4])
    end_year = datetime.datetime.now(datetime.timezone.utc).year
    total_commits = 0

    for year in range(start_year, end_year + 1):
        root = "viewer" if use_viewer else f'user(login: "{USERNAME}")'
        col = gql(
            f"""
            {{
              {root} {{
                contributionsCollection(from: "{year}-01-01T00:00:00Z", to: "{year}-12-31T23:59:59Z") {{
                  totalCommitContributions
                  restrictedContributionsCount
                }}
              }}
            }}
            """
        )
        node = col["viewer"] if use_viewer else col["user"]
        cc = node["contributionsCollection"]
        total_commits += cc["totalCommitContributions"] + cc["restrictedContributionsCount"]

    return {
        "repos": base["repositories"]["totalCount"],
        "commits": total_commits,
        "prs": base["pullRequests"]["totalCount"],
        "followers": base["followers"]["totalCount"],
        "mode": "viewer (public + private)" if use_viewer else "public-only",
    }


def kv_pair(y: int, k1: str, v1: str, k2: str, v2: str, w1: int = 23, w2: int = 30) -> str:
    d1 = max(2, w1 - len(k1) - len(v1) - 4)
    d2 = max(2, w2 - len(k2) - len(v2) - 4)
    return (
        f'    <text y="{y}">'
        f'<tspan class="cc">. </tspan>'
        f'<tspan class="key">{html.escape(k1)}</tspan>'
        f'<tspan class="cc">: {"." * d1} </tspan>'
        f'<tspan class="val">{html.escape(v1)}</tspan>'
        f'<tspan class="cc"> | </tspan>'
        f'<tspan class="key">{html.escape(k2)}</tspan>'
        f'<tspan class="cc">: {"." * d2} </tspan>'
        f'<tspan class="val">{html.escape(v2)}</tspan>'
        f"</text>"
    )


def main() -> None:
    stats = fetch_stats()
    print("Fetched stats:", json.dumps(stats))

    # Avoid downgrading private stats if workflow runs without a PAT secret
    if stats["mode"] == "public-only" and os.environ.get("ALLOW_PUBLIC_FALLBACK") != "1":
        print("Skipping SVG overwrite because GH_STATS_TOKEN is not configured (would hide private commits/PRs).")
        return

    with open(SVG_PATH, "r", encoding="utf-8") as f:
        svg = f.read()

    l1 = kv_pair(358, "Repos", f'{stats["repos"]:,}', "Commits", f'{stats["commits"]:,}')
    l2 = kv_pair(378, "Pull Requests", f'{stats["prs"]:,}', "Followers", f'{stats["followers"]:,}')

    new_svg = re.sub(r'    <text y="358">.*?</text>', l1, svg)
    new_svg = re.sub(r'    <text y="378">.*?</text>', l2, new_svg)

    if new_svg != svg:
        with open(SVG_PATH, "w", encoding="utf-8") as f:
            f.write(new_svg)
        print("Updated assets/neofetch.svg")
    else:
        print("No changes needed")


if __name__ == "__main__":
    main()
