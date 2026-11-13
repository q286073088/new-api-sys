#!/usr/bin/env python3
"""Back up MySQL and upgrade the existing Aliyun new-api master."""

import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import time
import uuid

DEFAULT_MAX_REQUEST_BODY_MB = "32"


def docker(*arguments):
    return subprocess.check_output(["docker", *arguments], text=True).strip()


def file_sha256(path):
    digest = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def release_image_ids(archive_path, release):
    """Bind config and manifest IDs to the same tagged image in the verified archive."""
    with tarfile.open(archive_path, "r:*") as archive:
        entries = json.load(archive.extractfile("manifest.json"))
        matches = [entry for entry in entries if release["ImageTag"] in (entry.get("RepoTags") or [])]
        if len(matches) != 1:
            raise RuntimeError("The image archive does not contain one unambiguous release tag.")
        config_bytes = archive.extractfile(matches[0]["Config"]).read()
        config = json.loads(config_bytes)
        config_id = "sha256:" + hashlib.sha256(config_bytes).hexdigest()
        if (config.get("os"), config.get("architecture")) != (release["OS"], release["Architecture"]):
            raise RuntimeError("The image archive platform differs from the release metadata.")
        identities = {config_id}
        index_members = [member for member in archive.getmembers() if member.name == "index.json"]
        pending = json.load(archive.extractfile(index_members[0])).get("manifests", []) if index_members else []
        visited = set()
        indexes = {}
        while pending:
            descriptor = pending.pop()
            digest = descriptor["digest"]
            if digest in visited:
                continue
            if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
                raise RuntimeError("The image archive contains an unsupported manifest digest.")
            visited.add(digest)
            blob = archive.extractfile("blobs/sha256/" + digest[7:]).read()
            if "sha256:" + hashlib.sha256(blob).hexdigest() != digest:
                raise RuntimeError("The image archive contains a manifest with an invalid digest.")
            manifest = json.loads(blob)
            if manifest.get("config", {}).get("digest") == config_id:
                identities.add(digest)
            elif "manifests" in manifest:
                indexes[digest] = [child["digest"] for child in manifest["manifests"]]
                pending.extend(manifest["manifests"])
        # A containerd image can be identified by an index containing the chosen
        # platform manifest. Only accept indexes linked to the verified config.
        while True:
            parents = {digest for digest, children in indexes.items() if any(child in identities for child in children)}
            if parents <= identities:
                break
            identities.update(parents)
        if release["ImageID"] not in identities:
            raise RuntimeError("The release image ID does not identify the tagged image in the archive.")
        return identities


def save_deployment(bundle, state):
    temporary = bundle / "deployment.json.tmp"
    with temporary.open("w", encoding="utf-8") as output:
        json.dump(state, output, indent=2)
        output.flush()
        os.fsync(output.fileno())
    temporary.replace(bundle / "deployment.json")


def recover_master_configuration(container, workdir, source_compose=None, source_env=None):
    """Recover lost Compose inputs only when the running service proves a match."""
    labels = container["Config"]["Labels"]
    project = labels["com.docker.compose.project"]
    service = labels["com.docker.compose.service"]
    expected_hash = labels.get("com.docker.compose.config-hash")
    if not expected_hash:
        raise RuntimeError("Compose inputs are missing and the running container has no configuration fingerprint. Restore the original Compose/environment files first.")

    candidates = []
    if source_compose:
        candidates.append(([Path(filename).resolve(strict=True) for filename in source_compose],
                           [Path(filename).resolve(strict=True) for filename in source_env or []]))
    else:
        for filename in labels["com.docker.compose.project.config_files"].split(","):
            for name in ("compose.resolved.upgrade.json", "compose.resolved.before.json"):
                saved = Path(filename).parent / name
                if saved.is_file() and ([saved], []) not in candidates:
                    candidates.append(([saved], []))
        original_env = Path(workdir) / ".env"
        for name in ("compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"):
            original = Path(workdir) / name
            if original.is_file():
                files = [original]
                for suffix in (".yaml", ".yml"):
                    override = original.with_name(original.stem + ".override" + suffix)
                    if override.is_file():
                        files.append(override)
                        break
                candidates.append((files, [original_env] if original_env.is_file() else []))

    runtime_env = dict(item.split("=", 1) for item in container["Config"]["Env"])
    base = ["compose", "-p", project, "--project-directory", workdir]
    with tempfile.TemporaryDirectory(prefix=".new-api-compose-recovery-", dir=workdir) as temporary:
        scratch = Path(temporary)
        empty_env = scratch / "empty.env"
        empty_env.write_text("", encoding="utf-8")
        recovered = scratch / "compose.json"
        for config_files, env_files in candidates:
            command = list(base)
            for filename in env_files or [empty_env]:
                command.extend(["--env-file", str(filename)])
            for filename in config_files:
                command.extend(["-f", str(filename)])
            try:
                configuration = json.loads(docker(*command, "config", "--format", "json"))
                application = configuration["services"][service]
                # The previous upgrade changed exactly these settings. Recover
                # their current values before comparing the Compose fingerprint.
                application["image"] = container["Config"].get("Image") or container["Image"]
                application["pull_policy"] = "never"
                application.setdefault("environment", {}).update({
                    key: runtime_env[key].replace("$", "$$")
                    for key in ("NODE_TYPE", "NODE_NAME", "VERSION") if key in runtime_env
                })
                recovered.write_text(json.dumps(configuration, indent=2), encoding="utf-8")
                fingerprints = docker(*base, "--env-file", str(empty_env), "-f", str(recovered), "config", "--hash", service)
                hashes = dict(line.split() for line in fingerprints.splitlines() if len(line.split()) == 2)
                if hashes.get(service) != expected_hash and application.get("depends_on"):
                    # Some Compose versions drop dependencies for up --no-deps
                    # before storing the container hash, but not for config --hash.
                    without_dependencies = json.loads(json.dumps(configuration))
                    without_dependencies["services"][service].pop("depends_on", None)
                    recovered.write_text(json.dumps(without_dependencies, indent=2), encoding="utf-8")
                    fingerprints = docker(*base, "--env-file", str(empty_env), "-f", str(recovered), "config", "--hash", service)
                    hashes = dict(line.split() for line in fingerprints.splitlines() if len(line.split()) == 2)
                if hashes.get(service) != expected_hash:
                    continue

                # Service hashes contain logical volume/network names, not the
                # top-level names that decide which persistent data is attached.
                mounts = {mount["Destination"]: mount for mount in container.get("Mounts", [])}
                for volume in application.get("volumes", []):
                    mounted = mounts.get(volume["target"], {})
                    source = volume.get("source")
                    if volume["type"] == "bind":
                        if mounted.get("Type") != "bind" or mounted.get("Source") != source:
                            raise ValueError("Bind mount differs")
                    elif volume["type"] == "volume" and source:
                        expected_name = configuration.get("volumes", {}).get(source, {}).get("name", project + "_" + source)
                        if mounted.get("Type") != "volume" or mounted.get("Name") != expected_name:
                            raise ValueError("Named volume differs")
                networks = {configuration.get("networks", {}).get(name, {}).get("name", project + "_" + name)
                            for name in application.get("networks", {})}
                if networks != set(container.get("NetworkSettings", {}).get("Networks", {})):
                    continue
                print("Recovered Compose configuration matching the running master:", config_files[0], flush=True)
                return configuration, config_files, env_files
            except (OSError, ValueError, KeyError, subprocess.SubprocessError):
                continue
    raise RuntimeError("Recorded Compose inputs are missing. No saved or original configuration matches the running master's fingerprint, mounts and networks. Restore the original inputs, or specify --compose-file /path/to/compose.yml --env-file /path/to/.env. No application was stopped.")


def prepare_master(bundle, container_name, source_compose=None, source_env=None,
                   node_name=None):
    release = json.loads((bundle / "release.json").read_text(encoding="utf-8-sig"))
    snapshot = bundle / "server-backup" / (datetime.now().strftime("%Y%m%d-%H%M%S-") + uuid.uuid4().hex[:8])

    daemon_os, daemon_arch = docker("info", "--format", "{{.OSType}}/{{.Architecture}}").split("/", 1)
    daemon_arch = {"x86_64": "amd64", "aarch64": "arm64"}.get(daemon_arch, daemon_arch)
    if (daemon_os, daemon_arch) != (release["OS"], release["Architecture"]):
        raise RuntimeError("Server architecture differs from the release image. This package requires Linux x86_64/amd64.")

    container = json.loads(docker("inspect", container_name))[0]
    labels = container["Config"].get("Labels") or {}
    project = labels.get("com.docker.compose.project")
    service = labels.get("com.docker.compose.service")
    workdir = labels.get("com.docker.compose.project.working_dir")
    config_files = labels.get("com.docker.compose.project.config_files", "").split(",")
    if not project or not service or not workdir or not all(config_files):
        raise RuntimeError("This container is not managed by Docker Compose. Do not recreate it with guessed docker run arguments; collect its startup configuration first.")
    workdir = str(Path(workdir).resolve(strict=True))
    env_files = labels.get("com.docker.compose.project.environment_file", "")
    env_files = env_files.split(",") if env_files else []
    if not env_files and (Path(workdir) / ".env").is_file():
        env_files = [str(Path(workdir) / ".env")]

    base = ["compose", "-p", project, "--project-directory", workdir]
    for filename in env_files:
        base.extend(["--env-file", filename])
    for filename in config_files:
        base.extend(["-f", filename])
    missing_inputs = [filename for filename in (*config_files, *env_files) if not Path(filename).is_file()]
    if source_compose or missing_inputs:
        configuration, config_files, env_files = recover_master_configuration(container, workdir, source_compose, source_env)
    else:
        configuration = json.loads(docker(*base, "config", "--format", "json"))
    runtime_env = dict(item.split("=", 1) for item in container["Config"]["Env"])
    if node_name is None:
        node_name = runtime_env.get("NODE_NAME")
    configured_env = configuration["services"][service].get("environment", {})
    for key in ("SQL_DSN", "LOG_SQL_DSN", "REDIS_CONN_STRING", "SESSION_SECRET", "CRYPTO_SECRET", "NODE_TYPE"):
        # `compose config` escapes literal dollars so its output can be reused
        # as Compose input. Container inspection contains the unescaped value.
        configured_value = (configured_env.get(key) or "").replace("$$", "$")
        if configured_value != runtime_env.get(key, ""):
            raise RuntimeError("Compose and the running container differ for " + key + "; restore the original environment inputs first.")
    if runtime_env.get("NODE_TYPE") == "slave":
        raise RuntimeError("The selected container is a slave. Select the existing Aliyun master.")
    dsn = runtime_env.get("SQL_DSN", "")
    if "@tcp(" not in dsn or dsn.rsplit(")/", 1)[-1].split("?", 1)[0] != "new-api":
        raise RuntimeError("The selected master does not use the expected MySQL database new-api. Verify that it shares the 3011 database before proceeding.")
    if runtime_env.get("LOG_SQL_DSN"):
        raise RuntimeError("The master has a separate log database. Back up and plan its migration separately before using this shared-MySQL procedure.")

    if file_sha256(bundle / "new-api-image.tar") != release["ArchiveSHA256"]:
        raise RuntimeError("Image archive checksum mismatch; upload it again.")
    image_ids = release_image_ids(bundle / "new-api-image.tar", release)

    snapshot.mkdir(mode=0o700, parents=True)
    (snapshot / "container.before.json").write_text(json.dumps(container, indent=2), encoding="utf-8")
    (snapshot / "compose.resolved.before.json").write_text(json.dumps(configuration, indent=2), encoding="utf-8")
    service_environment = configuration["services"][service].get("environment") or {}
    if not str(service_environment.get("MAX_REQUEST_BODY_MB") or "").strip():
        service_environment["MAX_REQUEST_BODY_MB"] = DEFAULT_MAX_REQUEST_BODY_MB
    configuration["services"][service]["environment"] = service_environment
    # Keep runtime inputs under the original Compose project, independent of
    # upload bundles and backup retention. Store resolved JSON so no previous
    # release's interpolation environment or overlay is needed on the next run.
    runtime = Path(workdir) / ".new-api-deployment" / snapshot.name
    runtime.mkdir(mode=0o700, parents=True)
    (runtime / "empty.env").write_text("", encoding="utf-8")
    (runtime / "compose.base.json").write_text(json.dumps(configuration, indent=2), encoding="utf-8")
    frozen_base = ["compose", "-p", project, "--project-directory", workdir,
                   "--env-file", str(runtime / "empty.env"), "-f", str(runtime / "compose.base.json")]
    for index, filename in enumerate(env_files):
        saved = snapshot / ("environment-" + str(index) + ".env")
        shutil.copyfile(filename, saved)
    for index, filename in enumerate(config_files):
        saved = snapshot / ("compose-" + str(index) + Path(filename).suffix)
        shutil.copyfile(filename, saved)
    frozen = json.loads(docker(*frozen_base, "config", "--format", "json"))
    if frozen != configuration:
        raise RuntimeError("Freezing the resolved Compose configuration changed its meaning; no application was stopped.")

    docker("image", "save", "--output", str(snapshot / "previous-image.tar"), container["Image"])
    docker("image", "load", "--input", str(bundle / "new-api-image.tar"))
    image = json.loads(docker("image", "inspect", release["ImageTag"]))[0]
    if image["Id"] not in image_ids or (image["Os"], image["Architecture"]) != (release["OS"], release["Architecture"]):
        raise RuntimeError("Loaded image does not match the prepared release. Expected "
                           + release["OS"] + "/" + release["Architecture"] + " with ID in " + ", ".join(sorted(image_ids))
                           + "; got " + image["Id"] + " " + image["Os"] + "/" + image["Architecture"] + ".")

    upgrade = {"services": {service: {
        "image": image["Id"], "pull_policy": "never",
        "environment": {
            "NODE_TYPE": "master",
            **({"NODE_NAME": node_name} if node_name else {}),
            "VERSION": release["Version"],
        }
    }}}
    rollback = {"services": {service: {"image": container["Image"], "pull_policy": "never"}}}
    upgrade_configuration = None
    for name, overlay in (("upgrade", upgrade), ("rollback", rollback)):
        filename = runtime / ("compose." + name + ".json")
        filename.write_text(json.dumps(overlay, indent=2), encoding="utf-8")
        merged = json.loads(docker(*frozen_base, "-f", str(filename), "config", "--format", "json"))
        expected = json.loads(json.dumps(configuration))
        expected_service = expected["services"][service]
        expected_service.update({key: value for key, value in overlay["services"][service].items() if key != "environment"})
        expected_service.setdefault("environment", {}).update(overlay["services"][service].get("environment", {}))
        if merged != expected:
            raise RuntimeError("The " + name + " overlay changes unexpected settings; inspect the rendered configuration before deploying.")
        if name == "upgrade":
            upgrade_configuration = merged

    (snapshot / "compose.resolved.upgrade.json").write_text(json.dumps(upgrade_configuration, indent=2), encoding="utf-8")

    state = {
        "container": container_name, "project": project, "service": service,
        "base": frozen_base, "snapshot": str(snapshot), "runtime_directory": str(runtime),
        "original_image": container["Image"], "image": image["Id"],
        "release_image": release["ImageID"],
        "version": release["Version"], "upgrade": str(runtime / "compose.upgrade.json"),
        "rollback": str(runtime / "compose.rollback.json"),
    }
    save_deployment(bundle, state)
    print("Prepared existing master:", container_name, flush=True)
    print("Compose project/service:", project, "/", service)
    print("Node name:", node_name or "(automatic hostname)", flush=True)
    print("Expected release version:", release["Version"])
    return state


# Read the official MySQL container's existing password without putting its value
# in command arguments, host environment variables, or log output.
MYSQL_AUTH = r'''
set -eu
if [ -n "${MYSQL_ROOT_PASSWORD:-}" ]; then
    MYSQL_PWD="$MYSQL_ROOT_PASSWORD"
elif [ -n "${MYSQL_ROOT_PASSWORD_FILE:-}" ]; then
    MYSQL_PWD="$(cat -- "$MYSQL_ROOT_PASSWORD_FILE")"
else
    echo 'MYSQL_ROOT_PASSWORD or MYSQL_ROOT_PASSWORD_FILE is required in the MySQL container.' >&2
    exit 1
fi
export MYSQL_PWD
exec "$@"
'''


def mysql_arguments(container, executable, *arguments):
    return ["exec", container, "sh", "-c", MYSQL_AUTH, "new-api-backup", executable,
            "--user=root", "--default-character-set=utf8mb4", *arguments]


def check_mysql_target(state, mysql_name):
    app = json.loads(docker("inspect", state["container"]))[0]
    mysql = json.loads(docker("inspect", mysql_name))[0]
    if not mysql["State"]["Running"]:
        raise RuntimeError("MySQL is not running; it will not be started or recreated by this script.")
    if (mysql["Config"].get("Labels") or {}).get("com.docker.compose.project") != state["project"]:
        raise RuntimeError("The MySQL container does not belong to the existing new-api Compose project.")
    environment = dict(item.split("=", 1) for item in app["Config"]["Env"])
    match = re.search(r"@tcp\(([^():]+):(\d+)\)/([^?]+)(?:\?.*)?$", environment.get("SQL_DSN", ""))
    if not match or match[3] != "new-api" or environment.get("LOG_SQL_DSN"):
        raise RuntimeError("This upgrade requires the shared MySQL database new-api and no separate log database.")
    host, port = match[1], match[2]
    aliases = set()
    common_networks = app["NetworkSettings"]["Networks"].keys() & mysql["NetworkSettings"]["Networks"].keys()
    for name in common_networks:
        network = mysql["NetworkSettings"]["Networks"][name]
        aliases.update((mysql["Name"].lstrip("/"), mysql["Config"]["Hostname"]))
        aliases.update(network.get("Aliases") or [])
        aliases.add(network.get("IPAddress", ""))
    published = (mysql["HostConfig"].get("PortBindings") or {}).get("3306/tcp") or []
    matches_container = port == "3306" and host in aliases
    matches_published = any(binding["HostIp"] == host and binding["HostPort"] == port for binding in published)
    if not matches_container and not matches_published:
        raise RuntimeError("The application's MySQL endpoint does not match the selected MySQL container.")
    version = docker(*mysql_arguments(mysql_name, "mysql", "--batch", "--skip-column-names", "--execute", "SELECT VERSION()", "new-api"))
    return app, version


def backup_mysql(state, mysql_name, version):
    destination = Path(state["snapshot"]) / ("database-" + datetime.now().strftime("%Y%m%d-%H%M%S-") + uuid.uuid4().hex[:8])
    destination.mkdir(mode=0o700)
    partial = destination / "new-api.sql.partial"
    dump_args = mysql_arguments(
        mysql_name, "mysqldump", "--single-transaction", "--quick", "--routines", "--events",
        "--triggers", "--hex-blob", "--no-tablespaces", "--set-gtid-purged=OFF",
        "--column-statistics=0", "--comments", "--dump-date", "--databases", "new-api",
    )
    print("Backing up MySQL", version, "to", partial, flush=True)
    with partial.open("xb") as output:
        subprocess.run(["docker", *dump_args], stdout=output, check=True)
        output.flush()
        os.fsync(output.fileno())
    with partial.open("rb") as source:
        source.seek(max(0, partial.stat().st_size - 8192))
        tail = source.read().rstrip().splitlines()
        if not tail or not tail[-1].startswith(b"-- Dump completed on "):
            raise RuntimeError("The MySQL dump has no completion marker; the application image will not be changed.")
    dump_path = destination / "new-api.sql"
    partial.rename(dump_path)
    quota_sql = "SELECT COLUMN_NAME, DATA_TYPE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'users' AND COLUMN_NAME IN ('quota','used_quota','aff_quota','aff_history') ORDER BY COLUMN_NAME"
    columns = docker(*mysql_arguments(mysql_name, "mysql", "--batch", "--skip-column-names", "--execute", quota_sql, "new-api")).splitlines()
    quota_compatible = len(columns) == 4 and all(line.split("\t")[-1].lower() == "bigint" for line in columns)
    report = {
        "database": "new-api", "mysql_container": mysql_name, "mysql_version": version,
        "file": str(dump_path), "sha256": file_sha256(dump_path), "bytes": dump_path.stat().st_size,
        "quota_columns": columns, "quota_schema_compatible": quota_compatible,
        "completed_at": datetime.now(timezone.utc).isoformat(),
    }
    (destination / "backup.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
    if not quota_compatible:
        raise RuntimeError("MySQL backup succeeded, but the four wallet columns must be BIGINT before upgrading. Backup: " + str(destination))
    docker("cp", state["container"] + ":/data", str(destination / "app-data"))
    report["app_data"] = str(destination / "app-data")
    (destination / "backup.json").write_text(json.dumps(report, indent=2), encoding="utf-8")
    print("Backup verified:", dump_path, flush=True)
    return report


def wait_for_master(state):
    environment = dict(item.split("=", 1) for item in json.loads(docker("inspect", state["container"]))[0]["Config"]["Env"])
    port = environment.get("PORT", "3000")
    if not port.isdigit() or not 1 <= int(port) <= 65535:
        raise RuntimeError("Cannot determine the application's internal HTTP port.")
    deadline = time.monotonic() + 300
    while time.monotonic() < deadline:
        try:
            probe = subprocess.run(
                ["docker", "exec", state["container"], "wget", "-q", "-T", "5", "-O", "-", "http://127.0.0.1:" + port + "/api/status"],
                capture_output=True, text=True, timeout=15,
            )
            status = json.loads(probe.stdout) if probe.returncode == 0 else {}
        except (ValueError, subprocess.TimeoutExpired):
            status = {}
        if (isinstance(status, dict) and status.get("success") is True
                and isinstance(status.get("data"), dict) and status["data"].get("version") == state["version"]):
            return
        time.sleep(3)
    raise RuntimeError("The new master did not report the expected version within 300 seconds. Inspect logs; no automatic database or image rollback was performed.")


def upgrade_master(bundle, state, mysql_name, backup=False):
    app = json.loads(docker("inspect", state["container"]))[0]
    if app["Image"] == state["image"]:
        wait_for_master(state)
        print("Already running the requested release:", state["version"])
        return
    if app["Image"] != state["original_image"]:
        raise RuntimeError("The running image changed since preparation. Use a new release directory.")
    app, version = check_mysql_target(state, mysql_name)
    before = json.loads((Path(state["snapshot"]) / "container.before.json").read_text(encoding="utf-8"))
    if app["Config"]["Env"] != before["Config"]["Env"] or app["Config"].get("Labels") != before["Config"].get("Labels"):
        raise RuntimeError("The original container configuration changed since preparation. Use a new release directory.")
    expected = json.loads((Path(state["snapshot"]) / "compose.resolved.upgrade.json").read_text(encoding="utf-8"))
    actual = json.loads(docker(*state["base"], "-f", state["upgrade"], "config", "--format", "json"))
    if actual != expected:
        raise RuntimeError("The prepared Compose configuration changed. No service was stopped; use a new release directory.")
    print("Stopping the master application; MySQL and Redis remain running.", flush=True)
    try:
        docker(*state["base"], "stop", state["service"])
        if backup:
            print("Backing up MySQL and /data before replacing the image.", flush=True)
            backup = backup_mysql(state, mysql_name, version)
            state["last_backup"] = backup
        else:
            print("No database backup requested; the previous image remains saved in the snapshot.", flush=True)
        state["migration_started_at"] = datetime.now(timezone.utc).isoformat()
        save_deployment(bundle, state)
    except (OSError, RuntimeError, subprocess.SubprocessError, KeyboardInterrupt):
        if app["State"]["Running"]:
            try:
                docker(*state["base"], "start", state["service"])
            except (OSError, subprocess.SubprocessError) as recovery_error:
                print("The image was not replaced, but restarting the original master failed:", recovery_error, file=sys.stderr, flush=True)
            else:
                print("Pre-upgrade checks failed. The original master was restarted; its image was not replaced.", file=sys.stderr, flush=True)
        raise
    print("Starting the new master and database migrations:", state["version"], flush=True)
    try:
        docker(*state["base"], "-f", state["upgrade"], "up", "-d", "--no-deps", "--no-build", "--pull", "never", state["service"])
        if json.loads(docker("inspect", state["container"]))[0]["Image"] != state["image"]:
            raise RuntimeError("The recreated master does not use the requested image.")
        wait_for_master(state)
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError, KeyboardInterrupt):
        print("Upgrade did not finish. Keep replicas stopped and run bash manage.sh logs. Database migrations may have started; no automatic database or image rollback was performed.", file=sys.stderr, flush=True)
        raise
    state["upgraded_at"] = datetime.now(timezone.utc).isoformat()
    save_deployment(bundle, state)
    print("Upgrade succeeded:", state["version"])
    if backup:
        print("Database backup:", backup["file"])
    else:
        print("No database backup was requested for this upgrade.")
    print("The local 3011 replica can now be upgraded with deploy/local-3011/upgrade.ps1.")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("container", nargs="?", default="new-api-new-api-1")
    parser.add_argument("--mysql-container", default="new-api-mysql-1")
    parser.add_argument("--node-name", default=argparse.SUPPRESS,
                        help="Stable NODE_NAME for this master. Existing values are preserved when omitted.")
    parser.add_argument("--compose-file", action="append", dest="source_compose", help="Original Compose input for recovery; repeat for overlays. Must match the running master.")
    parser.add_argument("--backup", action="store_true",
                        help="Dump MySQL and copy /data before replacing the image. Off by default; the previous image is always saved.")
    parser.add_argument("--env-file", action="append", dest="source_env", help="Original interpolation environment for --compose-file; repeat in precedence order.")
    parser.add_argument("--action", choices=("prepare", "upgrade", "status", "logs", "stop", "resume-existing", "rollback"), default="prepare")
    args = parser.parse_args()
    if args.source_env and not args.source_compose:
        parser.error("--env-file requires --compose-file")
    os.umask(0o077)
    bundle = Path(__file__).resolve().parent
    if args.action == "status":
        print(docker("inspect", args.container, "--format", "{{.Name}} {{.Config.Image}} {{.State.Status}}"))
        return
    if args.action == "logs":
        subprocess.run(["docker", "logs", "--tail=100", args.container], check=True)
        return
    state_file = bundle / "deployment.json"
    if state_file.exists():
        if args.source_compose:
            raise RuntimeError("This release is already prepared; source overrides cannot replace its saved deployment. Use a new release directory.")
        state = json.loads(state_file.read_text(encoding="utf-8"))
        release = json.loads((bundle / "release.json").read_text(encoding="utf-8-sig"))
        if state["container"] != args.container or state.get("release_image", state["image"]) != release["ImageID"]:
            raise RuntimeError("The saved deployment belongs to a different container or image.")
        requested_node_name = getattr(args, "node_name", None)
        if requested_node_name is not None:
            prepared = json.loads(Path(state["upgrade"]).read_text(encoding="utf-8"))
            environment = prepared["services"][state["service"]].get("environment") or {}
            if environment.get("NODE_NAME") != requested_node_name:
                raise RuntimeError("This release is already prepared with a different NODE_NAME. Use a new release directory.")
    else:
        if args.action not in ("prepare", "upgrade"):
            raise RuntimeError("No deployment has been prepared. Run bash manage.sh upgrade or prepare first.")
        state = prepare_master(bundle, args.container, args.source_compose, args.source_env, getattr(args, "node_name", None))
    if args.action == "prepare":
        print("Preparation complete. No application was restarted.")
    elif args.action == "upgrade":
        upgrade_master(bundle, state, args.mysql_container, backup=args.backup)
    elif args.action == "stop":
        docker(*state["base"], "stop", state["service"])
    elif args.action == "resume-existing":
        docker(*state["base"], "start", state["service"])
    elif args.action == "rollback":
        print("Image-only rollback: the database is not restored.", file=sys.stderr)
        docker(*state["base"], "-f", state["rollback"], "config", "--quiet")
        docker(*state["base"], "stop", state["service"])
        docker(*state["base"], "-f", state["rollback"], "up", "-d", "--no-deps", "--no-build", "--pull", "never", state["service"])


if __name__ == "__main__":
    try:
        main()
    except KeyboardInterrupt:
        print("Operation interrupted.", file=sys.stderr)
        sys.exit(130)
    except (OSError, ValueError, KeyError, RuntimeError, tarfile.TarError, subprocess.SubprocessError) as error:
        print("Operation stopped:", error, file=sys.stderr)
        sys.exit(1)
