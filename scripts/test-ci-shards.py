#!/usr/bin/env python3
import copy
import runpy
from unittest import mock
import json
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
CHECK = ROOT / "scripts" / "check-ci-shards.py"
GENERATE = ROOT / "scripts" / "generate-ci-shards.py"

PACKAGES = {
    "linux": [
        "lsp-trace/cmd/lsp-trace-mcp",
        "lsp-trace/internal/censuschunking",
        "lsp-trace/internal/censuscontinuation",
        "lsp-trace/internal/example",
        "lsp-trace/sessionruntime",
    ],
    "darwin": [
        "lsp-trace/cmd/lsp-trace-mcp",
        "lsp-trace/internal/censuschunking",
        "lsp-trace/internal/censuscontinuation",
        "lsp-trace/internal/example",
        "lsp-trace/sessionruntime",
    ],
}


class CIShardsTest(unittest.TestCase):
    def generate(self):
        with tempfile.TemporaryDirectory() as td:
            package_file = Path(td) / "packages.json"
            output = Path(td) / "manifest.json"
            package_file.write_text(json.dumps(PACKAGES))
            subprocess.run(
                ["python3", str(GENERATE), "--packages-file", str(package_file), "--output", str(output)],
                cwd=ROOT,
                check=True,
            )
            return json.loads(output.read_text())

    def check(self, manifest, expected=True, packages=PACKAGES, selector=()):
        with tempfile.TemporaryDirectory() as td:
            manifest_file = Path(td) / "manifest.json"
            package_file = Path(td) / "packages.json"
            manifest_file.write_text(json.dumps(manifest))
            package_file.write_text(json.dumps(packages))
            result = subprocess.run(
                ["python3", str(CHECK), "--manifest", str(manifest_file), "--packages-file", str(package_file), *selector],
                cwd=ROOT,
                text=True,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE if selector else subprocess.STDOUT,
            )
            self.assertEqual(result.returncode == 0, expected, result.stderr or result.stdout)
            if selector and not expected:
                self.assertEqual(result.stdout, "")
            return result.stdout

    def recompute_shard_weights(self, manifest):
        weights = manifest["weights"]["packages"]
        fallback = manifest["weights"]["fallback"]
        for platform in manifest["platforms"].values():
            for shard in platform["shards"]:
                shard["weight"] = sum(weights.get(package, fallback) for package in shard["packages"])
        return manifest

    def test_generated_manifest_is_deterministic_and_valid(self):
        first = self.generate()
        second = self.generate()
        self.assertEqual(first, second)
        self.assertEqual(self.check(first), "PASS CI shard manifest accounting\n")
        self.assertEqual(len(first["platforms"]["linux"]["shards"]), 5)
        self.assertEqual(len(first["platforms"]["darwin"]["shards"]), 4)
        reserved = next(shard for shard in first["platforms"]["linux"]["shards"] if shard["id"] == "linux-5")
        self.assertEqual(reserved["packages"], ["lsp-trace/sessionruntime"])

    def test_common_inventory_cannot_be_omitted_on_either_platform(self):
        packages = {platform: values + ['lsp-trace/inventory'] for platform, values in PACKAGES.items()}
        manifest = runpy.run_path(str(GENERATE))['build'](packages)
        self.check(manifest, packages=packages)
        for platform in ('linux', 'darwin'):
            with self.subTest(platform=platform):
                omitted = copy.deepcopy(manifest)
                owner = next(s for s in omitted['platforms'][platform]['shards'] if 'lsp-trace/inventory' in s['packages'])
                owner['packages'].remove('lsp-trace/inventory')
                self.recompute_shard_weights(omitted)
                self.assertEqual(self.check(omitted, expected=False, packages=packages),
                                 f"FAIL {platform}: omitted packages: ['lsp-trace/inventory']\n")

    def test_canonical_owner_moves_and_missing_duplicate_owners_fail_closed(self):
        checker = runpy.run_path(str(CHECK))
        build = runpy.run_path(str(GENERATE))['build']
        package = checker['LINUX_SUPERVISION_PACKAGE']
        packages = {p: values + [package] for p, values in PACKAGES.items()}
        first = checker['canonical_owner'](build(packages), packages, 'linux', package)
        observed = {first}
        for count in range(1, 12):
            moved_packages = {p: values + [f'lsp-trace/a{i}' for i in range(count)] for p, values in packages.items()}
            manifest = build(moved_packages)
            owner = checker['canonical_owner'](manifest, moved_packages, 'linux', package)
            observed.add(owner)
            self.assertIn(package, next(s for s in manifest['platforms']['linux']['shards'] if s['id'] == owner)['packages'])
        self.assertGreater(len(observed), 1, 'fixture must actually move the canonical owner')
        missing = copy.deepcopy(packages)
        missing['linux'].remove(package)
        with self.assertRaisesRegex(ValueError, 'exactly one canonical owner'):
            checker['canonical_owner'](build(missing), missing, 'linux', package)
        duplicate = build(packages)
        duplicate['platforms']['linux']['shards'][0]['packages'].append(package)
        with self.assertRaisesRegex(ValueError, 'duplicate packages'):
            checker['canonical_owner'](duplicate, packages, 'linux', package)

    def test_provider_markers_and_validated_workflow_outputs(self):
        checker = runpy.run_path(str(CHECK))
        build = runpy.run_path(str(GENERATE))['build']
        package = checker['LINUX_SUPERVISION_PACKAGE']
        packages = {p: values + [package] for p, values in PACKAGES.items()}
        manifest = build(packages)
        owner = checker['canonical_owner'](manifest, packages, 'linux', package)
        for platform in ('linux', 'darwin'):
            for shard in manifest['platforms'][platform]['shards']:
                expected_provider = bool(set(shard['packages']) & checker['EXPECTED_GOPLS'])
                self.assertIs(shard['needs_gopls'], expected_provider)
                for marker in (not expected_provider, 'true', 1, None):
                    malformed = copy.deepcopy(manifest)
                    next(s for s in malformed['platforms'][platform]['shards'] if s['id'] == shard['id'])['needs_gopls'] = marker
                    self.assertTrue(any('needs_gopls marker differs' in error for error in checker['validate'](malformed, packages)))
                with tempfile.TemporaryDirectory() as td:
                    base = Path(td)
                    for name, data in (('manifest', manifest), ('packages', packages)):
                        (base / name).write_text(json.dumps(data))
                    output = base / 'outputs'
                    argv = ['python3', str(CHECK), '--manifest', str(base / 'manifest'), '--packages-file', str(base / 'packages'),
                            '--platform', platform, '--shard', shard['id'], '--github-output', str(output)]
                    result = subprocess.run(argv, capture_output=True, text=True)
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(output.read_text(),
                                     'owns_linux_supervision=' + str(platform == 'linux' and shard['id'] == owner).lower() + '\n' +
                                     'needs_gopls=' + str(expected_provider).lower() + '\n')
                    bad = copy.deepcopy(manifest)
                    next(s for s in bad['platforms'][platform]['shards'] if s['id'] == shard['id'])['needs_gopls'] = not expected_provider
                    (base / 'manifest').write_text(json.dumps(bad))
                    output.unlink()
                    result = subprocess.run(argv, capture_output=True, text=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertFalse(output.exists(), 'invalid manifest must not publish prerequisite outputs')

    def test_invalid_selectors_do_not_publish_packages(self):
        manifest = self.generate()
        for selector in [("--platform", "linux"), ("--shard", "linux-1"),
                         ("--platform", "linux", "--shard", ""),
                         ("--platform", "linux", "--shard", "missing")]:
            with self.subTest(selector=selector):
                self.check(manifest, expected=False, selector=selector)

    def test_exclusive_package_mutations(self):
        base = self.generate()
        package = "lsp-trace/sessionruntime"
        reserved_id = "linux-5"

        co_located = copy.deepcopy(base)
        reserved = next(shard for shard in co_located["platforms"]["linux"]["shards"] if shard["id"] == reserved_id)
        reserved["packages"].append("lsp-trace/internal/example")
        source = next(shard for shard in co_located["platforms"]["linux"]["shards"] if shard["id"] != reserved_id and "lsp-trace/internal/example" in shard["packages"])
        source["packages"].remove("lsp-trace/internal/example")
        self.recompute_shard_weights(co_located)
        self.assertIn("FAIL linux: exclusive shard linux-5 must contain only ['lsp-trace/sessionruntime']", self.check(co_located, expected=False))

        missing = copy.deepcopy(base)
        next(shard for shard in missing["platforms"]["linux"]["shards"] if shard["id"] == reserved_id)["packages"].remove(package)
        self.recompute_shard_weights(missing)
        self.assertIn("FAIL linux: exclusive package lsp-trace/sessionruntime missing from linux-5", self.check(missing, expected=False))

        duplicate = copy.deepcopy(base)
        next(shard for shard in duplicate["platforms"]["linux"]["shards"] if shard["id"] != reserved_id)["packages"].append(package)
        self.recompute_shard_weights(duplicate)
        self.assertIn("FAIL linux: exclusive package lsp-trace/sessionruntime must appear only in linux-5", self.check(duplicate, expected=False))

        wrong_platform = copy.deepcopy(base)
        linux_reserved = next(shard for shard in wrong_platform["platforms"]["linux"]["shards"] if shard["id"] == reserved_id)
        wrong_platform["platforms"]["linux"]["shards"].remove(linux_reserved)
        wrong_platform["platforms"]["darwin"]["shards"].append(linux_reserved)
        self.assertNotEqual(self.check(wrong_platform, expected=False), "")

        reopened = copy.deepcopy(base)
        next(shard for shard in reopened["platforms"]["linux"]["shards"] if shard["id"] == reserved_id)["packages"].append("lsp-trace/internal/example")
        self.recompute_shard_weights(reopened)
        self.assertIn("FAIL linux: exclusive shard linux-5 must contain only ['lsp-trace/sessionruntime']", self.check(reopened, expected=False))

        comment_only = copy.deepcopy(base)
        comment_only["comment"] = "exclusive Linux shard policy"
        self.assertEqual(
            self.check(comment_only, expected=False),
            "FAIL manifest: unsupported keys: ['comment']\n",
        )

    def test_mutations_are_rejected_with_exact_diagnostics(self):
        base = self.generate()
        cases = []
        omitted = copy.deepcopy(base)
        removed = next(s for s in omitted["platforms"]["linux"]["shards"] if s["packages"])["packages"].pop()
        self.recompute_shard_weights(omitted)
        cases.append(("omitted", omitted, f"FAIL linux: omitted packages: ['{removed}']\n"))
        duplicated = copy.deepcopy(base)
        package = duplicated["platforms"]["linux"]["shards"][0]["packages"][0]
        duplicated["platforms"]["linux"]["shards"][1]["packages"].append(package)
        self.recompute_shard_weights(duplicated)
        cases.append(("duplicate", duplicated, f"FAIL linux: duplicate packages: ['{package}']\n"))
        unknown = copy.deepcopy(base)
        unknown["platforms"]["darwin"]["shards"][0]["packages"].append("lsp-trace/internal/unknown")
        self.recompute_shard_weights(unknown)
        cases.append(("unknown", unknown, "FAIL darwin: unknown packages: ['lsp-trace/internal/unknown']\n"))
        misplaced = copy.deepcopy(base)
        source = next(s for s in misplaced["platforms"]["darwin"]["shards"] if s["needs_gopls"])
        target = next(s for s in misplaced["platforms"]["darwin"]["shards"] if not s["needs_gopls"])
        source["packages"].remove("lsp-trace/cmd/lsp-trace-mcp")
        target["packages"].append("lsp-trace/cmd/lsp-trace-mcp")
        self.recompute_shard_weights(misplaced)
        cases.append(("gopls misplaced", misplaced,
                      "FAIL darwin: needs_gopls marker differs from canonical classification\n"
                      "FAIL darwin: needs_gopls marker differs from canonical classification\n"
                      "FAIL darwin: gopls package misplaced\n"))
        extra_platform = copy.deepcopy(base)
        extra_platform["platforms"]["windows"] = {"goos": "windows", "shards": []}
        cases.append(("platform", extra_platform, "FAIL platform keys must be exactly ['darwin', 'linux']\n"))
        weight_tamper = copy.deepcopy(base)
        weight_tamper["weights"]["packages"]["lsp-trace/internal/example"] = 999
        cases.append(("weight tamper", weight_tamper, "FAIL manifest weights differ from canonical policy\n"))
        weights_metadata = copy.deepcopy(base)
        weights_metadata["weights"]["manual"] = True
        cases.append(("weights metadata", weights_metadata, "FAIL manifest.weights: unsupported keys: ['manual']\n"))
        platform_metadata = copy.deepcopy(base)
        platform_metadata["platforms"]["linux"]["manual"] = True
        cases.append(("platform metadata", platform_metadata, "FAIL manifest.platforms.linux: unsupported keys: ['manual']\n"))
        shard_metadata = copy.deepcopy(base)
        shard_metadata["platforms"]["darwin"]["shards"][0]["manual"] = True
        cases.append(("shard metadata", shard_metadata, "FAIL manifest.platforms.darwin.shards[0]: unsupported keys: ['manual']\n"))
        noncanonical = copy.deepcopy(base)
        candidates = [s for s in noncanonical["platforms"]["linux"]["shards"] if s["id"] not in {"linux-1", "linux-2"} and s["packages"]]
        left, right = candidates[:2]
        left["packages"][0], right["packages"][0] = right["packages"][0], left["packages"][0]
        for shard in (left, right):
            shard['needs_gopls'] = 'lsp-trace/cmd/lsp-trace-mcp' in shard['packages']
        self.recompute_shard_weights(noncanonical)
        cases.append(("noncanonical assignment", noncanonical, "FAIL linux: assignment is not canonical deterministic LPT\n"))
        for name, manifest, diagnostic in cases:
            with self.subTest(name=name):
                self.assertEqual(self.check(manifest, expected=False), diagnostic)

    def test_malformed_batch_policy_is_rejected_by_package_and_runtime_guards(self):
        checker = runpy.run_path(str(CHECK))
        valid = copy.deepcopy(checker['POLICY'])
        manifest = self.generate()
        cases = [None, [], {}, {'packages': ['unknown'], 'max_roots': 0}]
        baseline = valid['root_batching']
        for field, values in {'packages': [[], ['unknown'], baseline['packages'] * 2, 'not-a-list', [{}]],
                              'max_roots': [0, 5, 32, 33, True, 4.0, '4', 32.0, '32'],
                              'toolchain': ['', 'go1.26.5', 'go1.26.6', 'go1.27.3', 'go1.27.5', None],
                              'compatibility': ['', None]}.items():
            for value in values:
                bad = copy.deepcopy(baseline); bad[field] = value; cases.append(bad)
            bad = copy.deepcopy(baseline); del bad[field]; cases.append(bad)
        bad = copy.deepcopy(baseline); bad['unsupported'] = True; cases.append(bad)
        for policy in cases:
            with self.subTest(policy=policy), mock.patch.dict(checker['POLICY'], {'root_batching': policy}):
                self.assertTrue(checker['validate'](manifest, PACKAGES))
        with mock.patch.dict(checker['POLICY'], {}, clear=True):
            self.assertTrue(checker['validate'](manifest, PACKAGES))

    def test_separate_invocation_planning_mode_is_pure_and_deterministic(self):
        # CLI planning takes retained inventory, never calls native go list/test.
        with tempfile.TemporaryDirectory() as td:
            directory = Path(td)
            package = 'lsp-trace/cmd/lsp-trace'
            inventory = {'version': 1, 'context': {'platform': 'darwin'}, 'inventory_id': 'fixture',
                         'packages': {package: {'roots': {'Test%03d' % n: 'Test' for n in range(65)}}}}
            ownership = {'platforms': {'darwin': {'shards': [{'id': 'darwin-2', 'packages': [package]}]}}}
            for name, value in (('inventory', inventory), ('ownership', ownership)):
                (directory / (name + '.json')).write_text(json.dumps(value))
            results = []
            for suffix in ('a', 'b'):
                output = directory / suffix
                subprocess.run(['python3', str(GENERATE), '--inventory', str(directory / 'inventory.json'),
                                '--manifest', str(directory / 'ownership.json'), '--shard', 'darwin-2',
                                '--output', str(output)], check=True)
                results.append(output.read_text())
            self.assertEqual(results[0], results[1])
            plan = json.loads(results[0])
            self.assertEqual([len(i['roots']) for i in plan['invocations']], [4] * 16 + [1])
            self.assertEqual([r for i in plan['invocations'] for r in i['roots']], sorted(inventory['packages'][package]['roots']))

    def test_unseen_packages_use_conservative_fallback(self):
        packages = copy.deepcopy(PACKAGES)
        packages["linux"].append("lsp-trace/internal/new-package")
        packages["darwin"].append("lsp-trace/internal/new-package")
        with tempfile.TemporaryDirectory() as td:
            package_file = Path(td) / "packages.json"
            output = Path(td) / "manifest.json"
            package_file.write_text(json.dumps(packages))
            subprocess.run(["python3", str(GENERATE), "--packages-file", str(package_file), "--output", str(output)], cwd=ROOT, check=True)
            manifest = json.loads(output.read_text())
            self.assertEqual(manifest["weights"]["fallback"], 300)
            self.check(manifest, packages=packages)


if __name__ == "__main__":
    unittest.main()
