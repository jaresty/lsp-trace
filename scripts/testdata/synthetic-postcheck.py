# Synthetic capture fixture. Tests inject the launcher; never native qualification.
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-synthetic-capture-', dir=os.environ['RUNNER_TEMP']))
invocation = {'id': 'synthetic-capture', 'packages': ['lsp-trace/cmd/lsp-trace'],
              'roots': ['TestSyntheticCapture'], 'selector': '^TestSyntheticCapture$'}
argv = ['go', 'test', '-json', '-race', '-tags', 'lsp_trace_controlled_describe_fixture',
        './cmd/lsp-trace', '-run', invocation['selector'], '-count=1', '-timeout=3m']
runner['save'](base / 'manifest.json', dict(invocation, argv=argv, state='pending'))
invocation.update(runner['capture'](argv, base, 'synthetic-capture', runner['launch']))
runner['save'](base / 'manifest.json', invocation)
result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)
runner['save'](base / 'go-test-summary.json', result)
# Child output stays in the artifact; only fixed diagnostic categories reach the log.
reason = 'capture identity mismatch or unsuccessful exit' if 'unsuccessful or mismatched capture identity' in result['errors'] else 'see shard timing artifact'
print('Synthetic capture postcheck:', 'success' if result['status'] == 'success' else 'failure: ' + reason)
raise SystemExit(0 if result['status'] == 'success' else 1)
