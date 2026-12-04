"""Darwin assignment producers and aggregate. No cross-runner mutable store."""
import json
import os
from pathlib import Path
import sys

import darwin_assignment as a


def ci_attempt(env, job):
    a.require(env.get('GITHUB_ACTIONS') == 'true' and env.get('GITHUB_JOB') == job, 'CI job identity')
    return {k: env['GITHUB_' + v] for k, v in [('repository','REPOSITORY'), ('revision','SHA'),
                                                ('run_id','RUN_ID'), ('run_attempt','RUN_ATTEMPT')]}


def authorities(base):
    return {k: base/'authority'/k for k in a.OWNERS}


def produce(r, runner, context, base, launcher, env):
    """Entered only after the standard checkout, package and toolchain checks."""
    attempt = ci_attempt(env, 'test-darwin')
    a.require(runner in a.OWNERS and attempt['revision'] == context['revision'], 'producer identity')
    # Exclusive create: never append to a previous invocation's output store.
    work = base
    (work/'invocations').mkdir()  # fail on reuse, including empty stale evidence
    (work/'authority').mkdir()
    bases = authorities(work)
    shards = json.loads((a.HERE/'ci-shards.json').read_text())['platforms']['darwin']['shards']
    checks = []
    for logical, directory in bases.items():
        directory.mkdir(parents=True)
        shard = next(s for s in shards if s['id'] == logical)
        records = {p: r['inventory_package'](p, directory, launcher)
                   for p in sorted(set(shard['packages']) & a.C['BATCH_PACKAGES'])}
        inventory = dict(version=1, context=context, packages=records)
        inventory['inventory_id'] = a.C['inventory_identity'](inventory)
        plan = a.G['invocation_plan'](inventory, shard)
        args = (plan, inventory, shard, context, directory)
        errors = a.C['validate_invocation_plan'](*args)
        for name, value in [('inventory',inventory), ('plan',plan), ('checker',dict(state='checked', errors=errors, inventory_id=inventory['inventory_id']))]:
            r['save'](directory/(name+'.json'), value)
        a.require(not errors and not plan['blocked_packages'], 'pre-execution source qualification')
        checks.append(args)
    expected = a.assignment(bases, attempt, before_execution=True)
    rows = [x for x in expected['rows'] if x['runner'] == runner]
    commands = []; actual = []; definitions = []
    with (work/'sequence.jsonl').open('x') as journal:
        for row in rows:
            argv = ['go','test','-json','-timeout=10m']
            if row['selector'] is not None: argv += ['-count=1','-run',row['selector']]
            argv += row['packages']
            identity = [row['logical'], row['id']]
            journal.write(json.dumps(['dispatch', *identity, argv])+'\n'); journal.flush()
            receipt = r['capture'](argv, work, 'invocations/'+row['id'], launcher)
            r['admit_capture'](receipt)  # quarantine stops all further launches/source reads
            commands.append([*identity, a.digest(receipt)])
            journal.write(json.dumps(['return', *commands[-1]])+'\n'); journal.flush()
            definition = {k:row[k] for k in ('id','selector','packages','roots')}
            definitions.append(definition); actual.append(dict(definition, **receipt))
    for args in checks:
        errors = a.C['validate_invocation_plan'](*args)
        r['save'](args[-1]/'checker-final.json', dict(state='checked', errors=errors))
        a.require(not errors, 'post-execution source qualification')
    manifest = dict(version=1, state='finished', context=context, invocations=actual, blocked_packages=[], errors=[])
    plan = dict(version=1, shard=runner, invocations=definitions, blocked_packages=[], context=context)
    summary = a.S['summarize_manifest'](manifest, plan, work)
    for name,value in [('manifest',manifest),('plan',plan),('go-test-summary',summary)]: r['save'](work/(name+'.json'),value)
    # The legacy setup writes pending placeholders at the root. Do not leave an
    # apparent pending or v1 single-shard inventory beside the two real authorities.
    for name in ('inventory', 'checker', 'checker-final'):
        r['save'](work/(name+'.json'), dict(version='darwin-authority-index/v1',
                  authorities={k:f'authority/{k}/{name}.json' for k in a.OWNERS}))
    r['save'](work/'execution-binding.json', dict(version=a.VERSION, runner=runner, job='test-darwin',
              attempt=attempt, semantic=expected['semantic'], custody=expected['custody'], commands=commands))
    return 0 if summary['status']=='success' else 1


def aggregate(artifacts, env):
    attempt = ci_attempt(env, 'repository-qualified')
    a.require(set(artifacts)==set(a.OWNERS), 'missing producer')
    expected = {k:a.assignment(authorities(path), attempt) for k,path in artifacts.items()}
    canonical = expected['darwin-2']
    for runner, local in expected.items():
        path = artifacts[runner]
        a.require(local['semantic'] == canonical['semantic'] and local['rows']==canonical['rows'], 'foreign local source/plan')
        binding = a.READ(path,'execution-binding.json')
        a.require(binding.get('job')=='test-darwin' and binding.get('runner') == runner and
                  binding.get('attempt') == attempt, 'producer job, matrix row or attempt')
        sequence=[]
        for row in (x for x in canonical['rows'] if x['runner']==runner):
            receipt = a.READ(path, 'invocations/'+row['id']+'/command.json')
            sequence.extend([['dispatch',row['logical'],row['id'],receipt['argv']],
                             ['return',row['logical'],row['id'],a.digest(receipt)]])
        with a.S['open_evidence'](path,'sequence.jsonl') as f:
            a.require([json.loads(line) for line in f]==sequence, 'dispatch/return sequence')
    return a.join(canonical,artifacts,verified_custody={k:v['custody'] for k,v in expected.items()})


if __name__=='__main__':
    root=Path(sys.argv[1]); paths={}
    for runner in a.OWNERS:
        # Each directory is populated by an explicit same-run upload ID from the producing matrix row.
        candidates=list((root/runner).glob('go-test-'+runner+'-*'))
        a.require(len(candidates)==1,'missing/ambiguous producer store')
        paths[runner]=candidates[0]
    print(json.dumps(aggregate(paths,os.environ),sort_keys=True))
