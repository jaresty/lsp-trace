"""Pure status-projection counterexamples; no reader build, child or store."""
import copy
import unittest

from test_single_profile import second_mixed_boundary, second_mixed_fields


class BoundaryTable(unittest.TestCase):
    def test_snapshot_matrix(self):
        schema = 'lsp-trace.census-owner.v1'
        run, store = 'a'*64, '/fixture/store'
        digest = lambda c: 'sha256:'+c*64
        ref = lambda c: {'ID': c*64, 'Bytes': 1}
        cli = ['lsp-trace', 'census', 'durable']
        status = cli+['status', run, '--store', store]
        acquire = cli+['acquire', run, digest('1'), '--store', store]
        def state(i):
            return dict(Schema=schema, RunID=run, Store=store, Head=digest(str(i)), TaskID='',
                        Acquisition=dict(Retained=i, Batches=i, Done=i==2, Unknown=False,
                                         Prefix=ref(str(i)), Denominator=digest('d')),
                        Operations={'status':status})
        prior = state(1)
        prior.update(Phase='RetainedAcquisition', Status='PARTIAL', Admissions=1,
                     Capability='RETAINED_PREFIX_CHECK_REQUIRED')
        prior['Operations']['acquire'] = acquire
        unavailable = 'RETAINED_ACQUISITION_CONTINUATION_UNAVAILABLE'
        spent = 'SPENT_OR_IN_PROGRESS_NO_REPLAY'
        missing = object()
        for label, phase, disposition, cap, count in [
                ('retained-committed','RetainedAcquisition','PARTIAL',unavailable,1),
                ('claim-committed','RetainedPreparation','PARTIAL_UNCERTAIN',spent,1),
                ('admission-committed','RetainedPreparation','INPUT_ADMITTED',unavailable,2),
                ('seal-claimed','Sealing','PARTIAL_UNCERTAIN',spent,2),
                ('seal-committed','Describe','PENDING','ORDINARY_CALLER_DESCRIBE',2)]:
            post = state(2)
            post.update(Phase=phase, Status=disposition, Capability=cap, Admissions=count)
            if label != 'retained-committed':
                post['RetainedInput'] = dict(RunID=run, Batch=1, Mixed=True,
                    Prefix=ref('2'), Denominator=digest('d'),
                    Output=ref('3') if count==2 else {'ID':'','Bytes':0})
            if phase == 'Describe':
                post['TaskID'] = 'e'*64
                post['Operations']['task'] = cli+['task',run,post['TaskID'],'--store',store]
            with self.subTest(label=label):
                self.assertEqual(second_mixed_boundary(prior, post, acquire), label)
            for value, expected in [(missing, 'unavailable'), (0, 'zero'), (1, 'charged'),
                                    ((1<<64)-1, 'charged'), (1<<64, 'unavailable'),
                                    (-1, 'unavailable'), (True, 'unavailable'), (False, 'unavailable'),
                                    (1.0, 'unavailable'), ('1', 'unavailable'), (None, 'unavailable')]:
                q = copy.deepcopy(post)
                q['CallerBytes'] = 1  # Unrelated top-level value is not a claim debit.
                if value is not missing and 'RetainedInput' in q:
                    q['RetainedInput']['CallerBytes'] = value
                debit = expected if label == 'claim-committed' else 'unavailable'
                with self.subTest(label=label, debit=value):
                    self.assertEqual(second_mixed_fields(prior,q,acquire),
                                     f' second_boundary={label} caller_debit={debit}')
            # Each row changes exactly one field of a previously accepted witness.
            for side in ('prior','post'):
                changes = [('Schema',None), ('RunID','b'*64), ('Store','/other'),
                           ('Head',[0]), ('Head',missing), ('Head','broken'), ('Head',digest('A')),
                           ('Head',digest('2' if side=='prior' else '1')),
                           ('Phase','Reviewed'), ('Status','CLAIMED'), ('Capability',None),
                           ('Admissions',True), ('Operations.status',[]), ('TaskID',None),
                           ('Acquisition.Slot',None), ('Acquisition.Inspection',{}),
                           ('Acquisition.Retained',True), ('Acquisition.Done',1 if side=='post' else 0),
                           ('Acquisition.Batches',True), ('Acquisition.Unknown',0),
                           ('Acquisition.Denominator',[]), ('Acquisition.Prefix',None),
                           ('Acquisition.Prefix.ID','A'*64), ('Acquisition.Prefix.Bytes',True),
                           ('Acquisition.Prefix.Bytes',(8<<20)+1), ('Acquisition.Prefix.extra',1)]
                if side=='prior':
                    changes += [('RetainedInput',{}), ('Operations.acquire',status)]
                elif label != 'retained-committed':
                    changes += [('RetainedInput',missing), ('RetainedInput.RunID','c'*64),
                                ('RetainedInput.Batch',True), ('RetainedInput.Mixed',1),
                                ('RetainedInput.Prefix.Bytes',True), ('RetainedInput.Denominator',digest('f')),
                                ('RetainedInput.Output.Bytes',False), ('RetainedInput.Output',missing)]
                else:
                    changes += [('RetainedInput',None)]
                if side=='post' and phase=='Describe':
                    changes += [('Status','PARTIAL_UNCERTAIN'), ('Operations.task',status)]
                for path,value in changes:
                    p,q=copy.deepcopy((prior,post)); obj=p if side=='prior' else q
                    keys=path.split('.')
                    for k in keys[:-1]: obj=obj[k]
                    if value is missing: del obj[keys[-1]]
                    else: obj[keys[-1]]=value
                    with self.subTest(label=label, side=side, field=path, value=value):
                        if isinstance(q.get('RetainedInput'), dict):
                            q['RetainedInput']['CallerBytes'] = 1
                        self.assertEqual(second_mixed_fields(p,q,acquire),
                                         ' second_boundary=unknown caller_debit=unavailable')
            self.assertEqual(second_mixed_boundary(prior,post,status),'unknown')
            # Keep both command copies consistent with the bad predecessor. A
            # command mismatch alone must not be what rejects a malformed head.
            for bad in ([0], 'broken', digest('A'), digest('2')):
                p = copy.deepcopy(prior)
                p['Head'] = bad
                p['Operations']['acquire'][5] = bad
                with self.subTest(label=label, consistent_bad_prior_head=bad):
                    self.assertEqual(second_mixed_boundary(p,post,p['Operations']['acquire']),'unknown')
            # A different byte count cannot turn an identical content ID into
            # a new retained prefix, even if the matching claim echoes it.
            q = copy.deepcopy(post)
            q['Acquisition']['Prefix'] = dict(prior['Acquisition']['Prefix'], Bytes=2)
            if 'RetainedInput' in q:
                q['RetainedInput']['Prefix'] = q['Acquisition']['Prefix']
            self.assertEqual(second_mixed_boundary(prior,q,acquire),'unknown')


if __name__ == '__main__': unittest.main()
