"""Copy published DysonSphereBox releases from Gitee to GitHub."""

import hashlib
from http.client import IncompleteRead
import json
import os
from pathlib import Path
import re
import shutil
import sys
from tempfile import TemporaryDirectory
from time import sleep
from urllib.error import HTTPError, URLError
from urllib.parse import quote, urlencode
from urllib.request import Request, urlopen


GITEE_REPO = "https://gitee.com/api/v5/repos/Dark-Skl/dyson-sphere-box"
GITEE_FILES = "https://gitee.com/Dark-Skl/dyson-sphere-box/releases/download/"
USER_AGENT = "DysonSphereBox-release-sync"
ASSETS = (
    "DysonSphereBox_windows_amd64.zip",
    "DysonSphereBox_windows_arm64.zip",
    "checksums.txt",
)


def request(url, method="GET", *, body=None, asset=None, github=False):
    headers = {"User-Agent": USER_AGENT}
    data = None
    if body is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(body).encode()
    elif asset is not None:
        headers["Content-Type"] = "application/octet-stream"
        headers["Content-Length"] = str(asset.stat().st_size)
        data = asset.open("rb")
    req = Request(url, data=data, method=method, headers=headers)
    if github:
        req.add_unredirected_header("Authorization", f"Bearer {os.environ['GH_TOKEN']}")
        req.add_header("Accept", "application/vnd.github+json")
        req.add_header("X-GitHub-Api-Version", "2022-11-28")
    try:
        with urlopen(req, timeout=90) as response:
            return json.load(response)
    finally:
        if asset is not None:
            data.close()


def list_items(url, *, github=False):
    page = 1
    while True:
        items = request(f"{url}?per_page=100&page={page}", github=github)
        yield from items
        if len(items) < 100:
            return
        page += 1


def tag_commits(repo, *, github=False):
    return {tag["name"]: tag["commit"]["sha"] for tag in list_items(
        f"{repo}/tags", github=github
    )}


def sha256(path):
    with path.open("rb") as content:
        return hashlib.file_digest(content, "sha256").hexdigest()


def download_file(url, output_path, tag):
    for attempt in range(1, 4):
        try:
            with (
                urlopen(Request(url, headers={"User-Agent": USER_AGENT}), timeout=45) as response,
                output_path.open("wb") as output,
            ):
                shutil.copyfileobj(response, output)
                length = response.headers.get("Content-Length")
                if length and output.tell() != int(length):
                    raise OSError("Incomplete download")
            return
        except (OSError, IncompleteRead) as error:
            permanent = isinstance(error, HTTPError) and error.code not in (408, 429, 500, 502, 503, 504)
            if permanent or attempt == 3:
                raise ValueError(f"Download failed for {output_path.name}: {error}") from error
            print(f"{tag}: retrying {output_path.name} after {error}", flush=True)
            sleep(3 * attempt)


def download_assets(source, directory):
    tag = source["tag_name"]
    encoded_tag = quote(tag, safe="")
    files = {asset["name"]: asset["browser_download_url"] for asset in source["assets"]}
    for name in ASSETS:
        if files.get(name) != f"{GITEE_FILES}{encoded_tag}/{name}":
            raise ValueError(f"Gitee is missing the expected attachment {name}")
        print(f"{tag}: downloading {name} from Gitee", flush=True)
        download_file(files[name], directory / name, tag)

    checksums = {}
    for line in (directory / "checksums.txt").read_text(encoding="utf-8-sig").splitlines():
        match = re.fullmatch(r"([a-fA-F0-9]{64})\s+\*?(.+)", line.strip())
        if match:
            digest, name = match.groups()
            checksums[name] = digest.lower()
    digests = {name: f"sha256:{sha256(directory / name)}" for name in ASSETS}
    for name in ASSETS[:-1]:
        if digests[name] != f"sha256:{checksums.get(name)}":
            raise ValueError(f"Gitee checksum mismatch for {name}")
    return digests


def sync_release(github_repo, source, existing, latest_tag):
    tag = source["tag_name"]
    if existing and not existing["draft"]:
        uploaded_names = {asset["name"] for asset in existing["assets"]
                          if asset["state"] == "uploaded"}
        if not set(ASSETS).issubset(uploaded_names):
            raise ValueError("Existing public release has incomplete assets")
        print(f"{tag}: already archived", flush=True)
        return
    if existing and existing["author"]["login"] != "github-actions[bot]":
        raise ValueError("Existing release draft belongs to another publisher")

    with TemporaryDirectory() as directory:
        files = Path(directory)
        digests = download_assets(source, files)
        release = existing or request(f"{github_repo}/releases", "POST", github=True, body={
            "tag_name": tag,
            "name": source["name"] or tag,
            "body": source["body"] or "",
            "draft": True,
            "prerelease": bool(source["prerelease"]),
        })
        release_url = f"{github_repo}/releases/{release['id']}"
        assets = {asset["name"]: asset for asset in release["assets"]}
        upload_url = release["upload_url"].split("{", 1)[0]
        if not upload_url.startswith("https://uploads.github.com/"):
            raise ValueError("Unexpected GitHub upload host")
        for name in ASSETS:
            if name not in assets:
                print(f"{tag}: uploading {name}", flush=True)
                assets[name] = request(
                    f"{upload_url}?{urlencode({'name': name})}", "POST",
                    asset=files / name, github=True,
                )
            if assets[name]["state"] != "uploaded" or assets[name].get("digest") != digests[name]:
                raise ValueError(f"GitHub asset differs from Gitee: {name}")
        request(release_url, "PATCH", github=True, body={
            "draft": False,
            "make_latest": "true" if tag == latest_tag and not source["prerelease"] else "false",
        })
        print(f"{tag}: published with {len(ASSETS)} verified assets", flush=True)


def main():
    github_repo = f"https://api.github.com/repos/{os.environ['GITHUB_REPOSITORY']}"
    only_tag = os.environ.get("RELEASE_TAG", "").strip()
    source_releases = sorted(
        (release for release in list_items(f"{GITEE_REPO}/releases") if not release.get("draft")),
        key=lambda release: release["created_at"],
    )
    latest_tag = next((release["tag_name"] for release in reversed(source_releases)
                       if not release["prerelease"]), None)
    if only_tag:
        source_releases = [release for release in source_releases
                           if release["tag_name"] == only_tag]
        if not source_releases:
            raise ValueError(f"Gitee has no published release for {only_tag}")
    github_releases = {release["tag_name"]: release for release in list_items(
        f"{github_repo}/releases", github=True
    )}
    source_tags = tag_commits(GITEE_REPO)
    github_tags = tag_commits(github_repo, github=True)
    failures = 0
    for source in source_releases:
        tag = source["tag_name"]
        if tag not in github_tags:
            print(f"{tag}: waiting for the GitHub tag mirror", flush=True)
            failures += bool(only_tag)
            continue
        try:
            if source_tags.get(tag) != github_tags[tag]:
                raise ValueError("The tags point to different commits")
            sync_release(github_repo, source, github_releases.get(tag), latest_tag)
        except (OSError, ValueError) as error:
            print(f"{tag}: {error}", file=sys.stderr, flush=True)
            failures += 1
    return int(bool(failures))


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (HTTPError, URLError, ValueError) as error:
        sys.exit(str(error))
