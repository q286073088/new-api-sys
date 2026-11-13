"""Safety regressions for the operator-run deployment script; no real Docker calls."""

import contextlib
import hashlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location("prepare_master", Path(__file__).with_name("prepare-master.py"))
deployment = importlib.util.module_from_spec(spec)
spec.loader.exec_module(deployment)

QUOTA_COLUMNS = "aff_history\tbigint\naff_quota\tbigint\nquota\tbigint\nused_quota\tbigint"
DUMP = b"-- MySQL dump\nCREATE DATABASE `new-api`;\n-- Dump completed on 2026-09-14 12:00:00\n"


class ImageIdentityTests(unittest.TestCase):
    @contextlib.contextmanager
    def release_fixture(self, unrelated_config=False, image_index=False, missing_environment=False,
                        missing_release=False, recovery_drift=None, no_dependencies=False, role_management=None,
                        node_name=None, max_request_body_mb=None):
        with tempfile.TemporaryDirectory(prefix="new-api-image-test-") as directory:
            root = Path(directory)
            bundle = root / "bundle"
            bundle.mkdir()
            tag = "fixture:new"
            config_bytes = json.dumps({"os": "linux", "architecture": "amd64", "rootfs": {"type": "layers", "diff_ids": []}}).encode()
            config_id = "sha256:" + hashlib.sha256(config_bytes).hexdigest()
            manifest_bytes = json.dumps({"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
                                        "config": {"digest": "sha256:" + "e" * 64 if unrelated_config else config_id,
                                                   "size": len(config_bytes)}, "layers": []}).encode()
            manifest_id = "sha256:" + hashlib.sha256(manifest_bytes).hexdigest()
            members = {
                "manifest.json": json.dumps([{"Config": "blobs/sha256/" + config_id[7:], "RepoTags": [tag], "Layers": []}]).encode(),
                "index.json": json.dumps({"schemaVersion": 2, "manifests": [{"digest": manifest_id}]}).encode(),
                "blobs/sha256/" + config_id[7:]: config_bytes,
                "blobs/sha256/" + manifest_id[7:]: manifest_bytes,
            }
            if image_index:
                index_bytes = json.dumps({"schemaVersion": 2, "manifests": [{"digest": manifest_id}]}).encode()
                manifest_id = "sha256:" + hashlib.sha256(index_bytes).hexdigest()
                members["blobs/sha256/" + manifest_id[7:]] = index_bytes
                members["index.json"] = json.dumps({"schemaVersion": 2, "manifests": [{"digest": manifest_id}]}).encode()
            archive = bundle / "new-api-image.tar"
            with tarfile.open(archive, "w") as output:
                for name, content in members.items():
                    member = tarfile.TarInfo(name)
                    member.size = len(content)
                    output.addfile(member, io.BytesIO(content))
            release = {"ImageID": config_id, "ImageTag": tag, "OS": "linux", "Architecture": "amd64",
                       "Version": "fixture-version", "ArchiveSHA256": deployment.file_sha256(archive)}
            (bundle / "release.json").write_text(json.dumps(release), encoding="utf-8")
            environment = {"SQL_DSN": "root:fixture@tcp(mysql:3306)/new-api", "NODE_TYPE": "master",
                           "VERSION": "previous-version", "USER_PREFERENCE": "keep"}
            if role_management is not None:
                environment["AUTHZ_ROLE_MANAGEMENT_ENABLED"] = role_management
            if node_name is not None:
                environment["NODE_NAME"] = node_name
            if max_request_body_mb is not None:
                environment["MAX_REQUEST_BODY_MB"] = max_request_body_mb
            configuration = {"services": {"new-api": {"image": "sha256:old", "environment": environment,
                "networks": {"default": None}, "volumes": [{"type": "volume", "source": "data", "target": "/data"}]}},
                "networks": {"default": {"name": "fixture_default"}}, "volumes": {"data": {"name": "fixture_data"}}}
            fingerprint = hashlib.sha256(json.dumps(configuration["services"]["new-api"], sort_keys=True).encode()).hexdigest()
            if no_dependencies:
                configuration["services"]["new-api"]["depends_on"] = {"redis": {"condition": "service_started"}}
                configuration["services"]["redis"] = {"image": "fixture:redis"}
            compose = root / "compose.json"
            compose.write_text(json.dumps(configuration), encoding="utf-8")
            container = {"Image": "sha256:old", "Config": {"Image": "sha256:old", "Env": [key + "=" + value for key, value in environment.items()],
                "Labels": {"com.docker.compose.project": "fixture", "com.docker.compose.service": "new-api",
                           "com.docker.compose.project.working_dir": str(root),
                           "com.docker.compose.config-hash": fingerprint,
                           "com.docker.compose.project.config_files": str(compose)}},
                "Mounts": [{"Type": "volume", "Name": "fixture_data", "Destination": "/data"}],
                "NetworkSettings": {"Networks": {"fixture_default": {}}}}
            if missing_environment:
                container["Config"]["Labels"]["com.docker.compose.project.environment_file"] = str(root / "environment-0.env")
                (root / "compose.resolved.upgrade.json").write_text(json.dumps(configuration), encoding="utf-8")
            if missing_release:
                lost = root / "deleted-release" / "server-backup"
                container["Config"]["Labels"]["com.docker.compose.project.config_files"] = str(lost / "compose-0.yml")
                container["Config"]["Labels"]["com.docker.compose.project.environment_file"] = str(lost / "environment-0.env")
                original = json.loads(json.dumps(configuration))
                original["services"]["new-api"]["image"] = "fixture:official"
                original["services"]["new-api"]["environment"].pop("VERSION")
                original["services"]["new-api"]["environment"].pop("USER_PREFERENCE")
                if recovery_drift == "volume":
                    original["volumes"]["data"]["name"] = "unrelated_data"
                elif recovery_drift == "network":
                    original["networks"]["default"]["name"] = "unrelated_network"
                elif recovery_drift == "environment":
                    original["services"]["new-api"]["environment"]["SQL_DSN"] = "root:changed@tcp(mysql:3306)/new-api"
                (root / "docker-compose.yml").write_text(json.dumps(original), encoding="utf-8")
                (root / "docker-compose.override.yml").write_text(json.dumps({"services": {"new-api": {
                    "environment": {"USER_PREFERENCE": "keep"}}}}), encoding="utf-8")
                (root / ".env").write_text("FIXTURE=original\n", encoding="utf-8")
            image = {"Id": manifest_id, "Os": "linux", "Architecture": "amd64"}

            def docker(*args):
                if args[0] == "info":
                    return "linux/amd64"
                if args[0] == "inspect":
                    return json.dumps([container])
                if args[:2] == ("image", "inspect"):
                    return json.dumps([image])
                if args[:2] in (("image", "save"), ("image", "load")):
                    return ""
                if args[0] == "compose" and "config" in args:
                    for index, arg in enumerate(args[:-1]):
                        if arg == "--env-file" and not Path(args[index + 1]).is_file():
                            raise RuntimeError("couldn't find env file: " + args[index + 1])
                    merged = {}
                    overlay_paths = [Path(args[i + 1]) for i, arg in enumerate(args) if arg == "-f"]
                    for filename in overlay_paths:
                        overlay = json.loads(filename.read_text(encoding="utf-8"))
                        for key, value in overlay.items():
                            if key != "services":
                                merged.setdefault(key, {}).update(value)
                        for name, application in overlay.get("services", {}).items():
                            service = merged.setdefault("services", {}).setdefault(name, {})
                            service.update({key: value for key, value in application.items() if key != "environment"})
                            service.setdefault("environment", {}).update(application.get("environment", {}))
                    if "--hash" in args:
                        application = dict(merged["services"]["new-api"])
                        application.pop("pull_policy", None)
                        return "new-api " + hashlib.sha256(json.dumps(application, sort_keys=True).encode()).hexdigest()
                    return json.dumps(merged)
                raise AssertionError("Preparation must not mutate services: " + str(args))

            with patch.object(deployment, "docker", docker), contextlib.redirect_stdout(io.StringIO()):
                yield bundle, release, image

    def test_containerd_manifest_id_is_accepted_and_saved_state_can_be_reused(self):
        with self.release_fixture() as (bundle, release, image):
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], image["Id"])
            self.assertEqual(state["release_image"], release["ImageID"])
            with patch.object(deployment, "__file__", str(bundle / "prepare-master.py")), \
                    patch.object(sys, "argv", ["prepare-master.py", "fixture-master", "--action", "prepare"]):
                deployment.main()

    def test_release_preserves_runtime_settings_without_a_role_management_override(self):
        for previous in (None, "false", "true"):
            with self.subTest(previous=previous), self.release_fixture(role_management=previous) as (bundle, release, image):
                state = deployment.prepare_master(bundle, "fixture-master")
                before = json.loads((Path(state["snapshot"]) / "compose.resolved.before.json").read_text(encoding="utf-8"))
                after = json.loads((Path(state["snapshot"]) / "compose.resolved.upgrade.json").read_text(encoding="utf-8"))
                expected = json.loads(json.dumps(before))
                application = expected["services"]["new-api"]
                application.update({"image": image["Id"], "pull_policy": "never"})
                application["environment"].setdefault("MAX_REQUEST_BODY_MB", "32")
                application["environment"].update({"NODE_TYPE": "master", "VERSION": release["Version"]})
                self.assertEqual(after, expected)
                self.assertEqual(before["services"]["new-api"]["environment"].get("AUTHZ_ROLE_MANAGEMENT_ENABLED"), previous)
                rollback = json.loads(Path(state["rollback"]).read_text(encoding="utf-8"))
                self.assertNotIn("environment", rollback["services"]["new-api"])

    def test_release_defaults_missing_or_blank_request_body_limit_and_preserves_explicit(self):
        for configured, expected in ((None, "32"), ("", "32"), ("64", "64")):
            with self.subTest(configured=configured), self.release_fixture(max_request_body_mb=configured) as (bundle, _, _):
                state = deployment.prepare_master(bundle, "fixture-master")
                after = json.loads((Path(state["snapshot"]) / "compose.resolved.upgrade.json").read_text(encoding="utf-8"))
                base = json.loads((Path(state["runtime_directory"]) / "compose.base.json").read_text(encoding="utf-8"))
                self.assertEqual(after["services"]["new-api"]["environment"]["MAX_REQUEST_BODY_MB"], expected)
                self.assertEqual(base["services"]["new-api"]["environment"]["MAX_REQUEST_BODY_MB"], expected)

    def test_master_preserves_its_node_name_and_accepts_an_explicit_override(self):
        for current, requested, expected in (
            ("new-api-master", None, "new-api-master"),
            ("aliyun-master-180", None, "aliyun-master-180"),
            ("new-api-master", "new-api-master", "new-api-master"),
        ):
            with self.subTest(current=current, requested=requested), self.release_fixture(node_name=current) as (bundle, _, _):
                state = deployment.prepare_master(bundle, "fixture-master", node_name=requested)
                after = json.loads((Path(state["snapshot"]) / "compose.resolved.upgrade.json").read_text(encoding="utf-8"))
                self.assertEqual(after["services"]["new-api"]["environment"]["NODE_NAME"], expected)
                self.assertEqual(after["services"]["new-api"]["environment"]["NODE_TYPE"], "master")

    def test_classic_config_id_still_works(self):
        with self.release_fixture() as (bundle, release, image):
            image["Id"] = release["ImageID"]
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], release["ImageID"])

    def test_next_release_recovers_when_the_previous_environment_file_is_missing(self):
        with self.release_fixture(missing_environment=True) as (bundle, release, image):
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], image["Id"])
            self.assertTrue((bundle / "deployment.json").is_file())

    def test_deleted_release_recovers_original_compose_and_override_without_old_paths(self):
        with self.release_fixture(missing_release=True) as (bundle, release, image):
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], image["Id"])
            configuration = json.loads((Path(state["snapshot"]) / "compose.resolved.before.json").read_text(encoding="utf-8"))
            self.assertEqual(configuration["services"]["new-api"]["environment"]["USER_PREFERENCE"], "keep")
            self.assertNotIn("deleted-release", " ".join(state["base"]))
            self.assertFalse(Path(state["upgrade"]).is_relative_to(bundle))
            self.assertTrue(Path(state["upgrade"]).is_file())

    def test_recovery_rejects_changed_environment_or_persistent_resource_names(self):
        for mismatch in ("environment", "volume", "network"):
            with self.subTest(mismatch=mismatch), self.release_fixture(missing_release=True, recovery_drift=mismatch) as (bundle, _, _):
                with self.assertRaisesRegex(RuntimeError, "No saved or original configuration matches"):
                    deployment.prepare_master(bundle, "fixture-master")
                self.assertFalse((bundle / "deployment.json").exists())

    def test_recovery_matches_containers_previously_started_with_no_deps(self):
        with self.release_fixture(missing_release=True, no_dependencies=True) as (bundle, _, _):
            state = deployment.prepare_master(bundle, "fixture-master")
            configuration = json.loads((Path(state["snapshot"]) / "compose.resolved.before.json").read_text(encoding="utf-8"))
            self.assertIn("redis", configuration["services"]["new-api"]["depends_on"])

    def test_manifest_must_reference_the_selected_config(self):
        with self.release_fixture(unrelated_config=True) as (bundle, release, image):
            with self.assertRaisesRegex(RuntimeError, "Loaded image does not match"):
                deployment.prepare_master(bundle, "fixture-master")

    def test_containerd_index_id_is_bound_to_its_platform_manifest(self):
        with self.release_fixture(image_index=True) as (bundle, release, image):
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], image["Id"])

    def test_release_exported_from_containerd_can_load_into_classic_store(self):
        with self.release_fixture() as (bundle, release, image):
            config_id = release["ImageID"]
            release["ImageID"] = image["Id"]
            (bundle / "release.json").write_text(json.dumps(release), encoding="utf-8")
            image["Id"] = config_id
            state = deployment.prepare_master(bundle, "fixture-master")
            self.assertEqual(state["image"], config_id)
            self.assertEqual(state["release_image"], release["ImageID"])

    def test_unrelated_image_or_wrong_architecture_is_rejected(self):
        for mismatch in ("image", "architecture"):
            with self.subTest(mismatch=mismatch), self.release_fixture() as (bundle, release, image):
                if mismatch == "image":
                    image["Id"] = "sha256:" + "f" * 64
                else:
                    image["Architecture"] = "arm64"
                with self.assertRaisesRegex(RuntimeError, "Loaded image does not match"):
                    deployment.prepare_master(bundle, "fixture-master")
                self.assertFalse((bundle / "deployment.json").exists())


class DeploymentFixture:
    def __init__(self, root, failure=None, running=True):
        self.root = root
        self.failure = failure
        self.events = []
        self.app = {
            "Image": "sha256:old",
            "State": {"Running": running},
            "Config": {"Env": ["SQL_DSN=root:fixture@tcp(mysql:3306)/new-api"],
                       "Labels": {"com.docker.compose.project": "fixture"}},
            "NetworkSettings": {"Networks": {"fixture_default": {}}},
        }
        self.mysql = {
            "Name": "/fixture-mysql-1", "State": {"Running": True},
            "Config": {"Hostname": "mysql-id", "Labels": {"com.docker.compose.project": "fixture"}},
            "NetworkSettings": {"Networks": {"fixture_default": {"Aliases": ["mysql"], "IPAddress": "172.30.0.2"}}},
            "HostConfig": {"PortBindings": None},
        }
        self.configuration = {"services": {"new-api": {"image": "sha256:new"}}}
        snapshot = root / "server-backup"
        snapshot.mkdir()
        (snapshot / "container.before.json").write_text(json.dumps(self.app), encoding="utf-8")
        (snapshot / "compose.resolved.upgrade.json").write_text(json.dumps(self.configuration), encoding="utf-8")
        self.state = {
            "container": "fixture-app-1", "project": "fixture", "service": "new-api",
            "snapshot": str(snapshot), "base": ["compose", "-p", "fixture"],
            "upgrade": str(root / "compose.upgrade.json"), "rollback": str(root / "compose.rollback.json"),
            "image": "sha256:new", "original_image": "sha256:old", "version": "fixture-version",
        }

    def docker(self, *args):
        if args[0] == "inspect":
            return json.dumps([self.mysql if args[1] == "fixture-mysql-1" else self.app])
        if args[0] == "compose":
            if "config" in args:
                return json.dumps({} if self.failure == "config_drift" else self.configuration)
            action = next(item for item in ("stop", "start", "up") if item in args)
            if args[-1] != "new-api":
                raise AssertionError("A database or unrelated service was selected for mutation")
            self.events.append(action)
            if action == "up":
                if not all(flag in args for flag in ("--no-deps", "--no-build", "--pull", "never")):
                    raise AssertionError("Image replacement must not rebuild, pull, or start dependencies")
                self.app["Image"] = self.state["image"]
            self.app["State"]["Running"] = action != "stop"
            return ""
        if args[0] == "exec":
            if "SELECT VERSION()" in args:
                if self.failure == "credentials":
                    raise subprocess.CalledProcessError(1, ["docker", "exec", "mysql"])
                return "8.2.0"
            return QUOTA_COLUMNS.replace("bigint", "int", 1) if self.failure == "int_wallet" else QUOTA_COLUMNS
        if args[0] == "cp":
            self.events.append("app-data")
            if self.failure == "app_data":
                raise subprocess.CalledProcessError(1, ["docker", "cp"])
            Path(args[-1]).mkdir()
            return ""
        raise AssertionError("Unexpected Docker action: " + str(args))

    def dump(self, args, stdout, check):
        if "mysqldump" not in args or "--single-transaction" not in args:
            raise AssertionError("Expected a streaming, transactional MySQL backup")
        self.events.append("dump")
        if self.failure == "dump_exit":
            stdout.write(b"partial")
            raise subprocess.CalledProcessError(1, ["docker", "exec", "mysqldump"])
        if self.failure == "interrupted":
            raise KeyboardInterrupt()
        stdout.write(DUMP + b"truncated data" if self.failure == "dump_truncated" else DUMP)

    def health(self, state):
        self.events.append("health")
        if self.failure == "health":
            raise RuntimeError("New master is unhealthy")


class UpgradeSafetyTests(unittest.TestCase):
    @contextlib.contextmanager
    def fixture(self, **kwargs):
        with tempfile.TemporaryDirectory(prefix="new-api-upgrade-test-") as directory:
            fixture = DeploymentFixture(Path(directory), **kwargs)
            with patch.object(deployment, "docker", fixture.docker), \
                    patch.object(deployment.subprocess, "run", fixture.dump), \
                    patch.object(deployment, "wait_for_master", fixture.health), \
                    contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
                yield fixture

    def test_backup_completes_before_image_replacement(self):
        with self.fixture() as fixture:
            deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
            self.assertEqual(fixture.events, ["stop", "dump", "app-data", "up", "health"])
            saved = json.loads((fixture.root / "deployment.json").read_text(encoding="utf-8"))
            backup = saved["last_backup"]
            self.assertEqual(Path(backup["file"]).read_bytes(), DUMP)
            self.assertEqual(backup["sha256"], hashlib.sha256(DUMP).hexdigest())
            self.assertTrue(Path(backup["app_data"]).is_dir())
            self.assertTrue(backup["quota_schema_compatible"])
            self.assertIn("upgraded_at", saved)

    def test_no_backup_is_the_default_and_skips_database_dump_and_app_data_copy(self):
        with self.fixture() as fixture:
            deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1")
            self.assertEqual(fixture.events, ["stop", "up", "health"])
            saved = json.loads((fixture.root / "deployment.json").read_text(encoding="utf-8"))
            self.assertNotIn("last_backup", saved)
            self.assertIn("upgraded_at", saved)
            self.assertEqual(fixture.app["Image"], "sha256:new")

    def test_backup_only_runs_when_explicitly_requested(self):
        with self.fixture() as fixture:
            deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
            self.assertEqual(fixture.events, ["stop", "dump", "app-data", "up", "health"])
            saved = json.loads((fixture.root / "deployment.json").read_text(encoding="utf-8"))
            self.assertIn("last_backup", saved)
            self.assertIn("upgraded_at", saved)
            self.assertEqual(fixture.app["Image"], "sha256:new")

    def test_backup_failures_keep_old_image_and_restart_original_service(self):
        for failure in ("dump_exit", "dump_truncated", "int_wallet", "app_data", "interrupted"):
            with self.subTest(failure=failure), self.fixture(failure=failure) as fixture:
                with self.assertRaises((RuntimeError, subprocess.SubprocessError, KeyboardInterrupt)):
                    deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
                self.assertEqual(fixture.app["Image"], "sha256:old")
                self.assertTrue(fixture.app["State"]["Running"])
                self.assertNotIn("up", fixture.events)
                self.assertEqual(fixture.events[-1], "start")

    def test_backup_failure_preserves_an_intentionally_stopped_service(self):
        with self.fixture(failure="dump_exit", running=False) as fixture:
            with self.assertRaises(subprocess.SubprocessError):
                deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
            self.assertFalse(fixture.app["State"]["Running"])
            self.assertNotIn("start", fixture.events)

    def test_preflight_failures_do_not_stop_services(self):
        for failure in ("credentials", "config_drift", "runtime_drift", "wrong_mysql", "no_shared_network", "changed_image"):
            with self.subTest(failure=failure), self.fixture(failure=failure) as fixture:
                if failure == "runtime_drift":
                    fixture.app["Config"]["Env"].append("SESSION_SECRET=changed")
                elif failure == "wrong_mysql":
                    fixture.mysql["Config"]["Labels"]["com.docker.compose.project"] = "unrelated"
                elif failure == "no_shared_network":
                    fixture.app["NetworkSettings"]["Networks"] = {"unrelated": {}}
                elif failure == "changed_image":
                    fixture.app["Image"] = "sha256:unrelated"
                with self.assertRaises((RuntimeError, subprocess.SubprocessError)):
                    deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1")
                self.assertEqual(fixture.events, [])

    def test_failed_state_save_restores_old_service_before_migrations(self):
        with self.fixture() as fixture, patch.object(deployment, "save_deployment", side_effect=OSError("disk full")):
            with self.assertRaises(OSError):
                deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
            self.assertEqual(fixture.events, ["stop", "dump", "app-data", "start"])
            self.assertEqual(fixture.app["Image"], "sha256:old")

    def test_post_migration_health_failure_never_restores_sql_or_old_image(self):
        with self.fixture(failure="health") as fixture:
            with self.assertRaises(RuntimeError):
                deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1", backup=True)
            self.assertEqual(fixture.events, ["stop", "dump", "app-data", "up", "health"])
            self.assertEqual(fixture.app["Image"], "sha256:new")
            saved = json.loads((fixture.root / "deployment.json").read_text(encoding="utf-8"))
            self.assertIn("last_backup", saved)
            self.assertNotIn("upgraded_at", saved)

    def test_repeating_successful_upgrade_does_not_stop_or_backup_again(self):
        with self.fixture() as fixture:
            fixture.app["Image"] = "sha256:new"
            deployment.upgrade_master(fixture.root, fixture.state, "fixture-mysql-1")
            self.assertEqual(fixture.events, ["health"])

    def test_private_published_mysql_endpoint_is_accepted(self):
        with self.fixture() as fixture:
            fixture.app["Config"]["Env"] = ["SQL_DSN=root:fixture@tcp(10.66.0.1:3306)/new-api"]
            fixture.mysql["HostConfig"]["PortBindings"] = {"3306/tcp": [{"HostIp": "10.66.0.1", "HostPort": "3306"}]}
            _, version = deployment.check_mysql_target(fixture.state, "fixture-mysql-1")
            self.assertEqual(version, "8.2.0")


class HealthCheckTests(unittest.TestCase):
    def test_waits_through_warmup_and_requires_the_exact_release_version(self):
        replies = [subprocess.TimeoutExpired("wget", 15)]
        for body in ("not-json", "[]", '{"success":true,"data":null}',
                     '{"success":true,"data":{"version":"old"}}',
                     '{"success":true,"data":{"version":"expected"}}'):
            replies.append(subprocess.CompletedProcess([], 0, stdout=body))
        state = {"container": "fixture-app", "version": "expected"}
        with patch.object(deployment, "docker", return_value='[{"Config":{"Env":["PORT=3000"]}}]'), \
                patch.object(deployment.subprocess, "run", side_effect=replies) as probe, \
                patch.object(deployment.time, "sleep"):
            deployment.wait_for_master(state)
            self.assertEqual(probe.call_count, len(replies))


if __name__ == "__main__":
    unittest.main()
