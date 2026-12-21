# Synthetic capture fixture. Tests inject the launcher; never native qualification.
import os, runpy, tempfile
from pathlib import Path
runner = runpy.run_path('scripts/run-ci-shard.py')
base = Path(tempfile.mkdtemp(prefix='go-test-synthetic-identity-', dir=os.environ['RUNNER_TEMP']))
identity_base = Path(os.environ['GOPLS_IDENTITY'])
try:
    identity = runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS'])
except (OSError, ValueError, KeyError) as error:
    print('gopls identity prerequisite refused; retained capture not started')
    raise SystemExit(1)
def checked_launch(argv, stdout, stderr):
    if runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS']) != identity:
        raise ValueError('gopls identity changed before launch')
    return runner['launch'](argv, stdout, stderr)
context = {'run_id': os.environ['GITHUB_RUN_ID'], 'run_attempt': os.environ['GITHUB_RUN_ATTEMPT'],
           'revision': os.environ['GITHUB_SHA'], 'job': os.environ['GITHUB_JOB'],
           'platform': os.environ['PLATFORM'], 'shard': os.environ['RETAINED_SHARD'], 'mode': 'synthetic-identity',
           'attempt': base.name, 'gopls_binary': os.environ['LSP_TRACE_RETAINED_GOPLS'],
           'gopls_pin': identity['version'], 'backend': 'synthetic-linux' if os.environ['PLATFORM'] == 'linux' else 'synthetic-darwin'}
invocation = {'id': 'synthetic-identity', 'packages': ['lsp-trace/cmd/lsp-trace'],
              'roots': ['TestSyntheticIdentityCapture'],
              'selector': '^TestSyntheticIdentityCapture$', 'context': context, 'gopls_identity': identity}
# Two sequential 15s acquisition leases, then remaining last-lease wait;
# 2m adds setup/reopen/inspection allowance, not a measured runtime claim.
argv = ['go', 'test', '-json', '-tags', 'lsp_trace_retained_native',
        './cmd/lsp-trace', '-run', invocation['selector'], '-count=1', '-timeout=2m']
runner['save'](base / 'manifest.json', dict(invocation, argv=argv, state='pending'))
invocation.update(runner['capture'](argv, base, 'synthetic-identity', checked_launch))
runner['save'](base / 'manifest.json', invocation)
result = runner['SUMMARY'].summarize_postcheck(invocation, base, expected_argv=argv)
if invocation.get('capture_stability') != 'quarantined-mutable':
    try:
        if runner['SUMMARY'].verify_gopls_identity(identity_base, os.environ['LSP_TRACE_RETAINED_GOPLS']) != identity:
            raise ValueError('gopls identity changed after capture')
    except (OSError, ValueError, KeyError) as error:
        result['status'] = 'failure'
        result['errors'].append(str(error))
result['context'] = context
result['gopls_identity'] = identity
runner['save'](base / 'go-test-summary.json', result)
# Child output stays in the artifact; only fixed diagnostic categories reach the log.
reason = 'capture identity mismatch or unsuccessful exit' if 'unsuccessful or mismatched capture identity' in result['errors'] else 'see shard timing artifact'
print('Retained native postcheck:', 'success' if result['status'] == 'success' else 'failure: ' + reason)
raise SystemExit(0 if result['status'] == 'success' else 1)
