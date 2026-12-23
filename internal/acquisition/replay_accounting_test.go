package acquisition

import "testing"

func TestReplayRecordsOriginalAccounting(t *testing.T) {
	a := item("a", 0)
	f := fixture()
	f.add(a)
	r := run(t, f, request(a))
	assertReplaySame(t, r, replayChecked(t, replayInputOf(r)))
	for _, name := range []string{"charge", "response-bytes", "params-bytes", "record-id", "pre-usage"} {
		t.Run(name, func(t *testing.T) {
			in := replayInputOf(r)
			in.Records = append([]RequestRecord(nil), r.Requests...)
			rec := &in.Records[0]
			switch name {
			case "charge":
				rec.EvidenceBytes++
			case "response-bytes":
				rec.Response = append([]byte(" "), rec.Response...)
			case "params-bytes":
				rec.Params = append([]byte(" "), rec.Params...)
				rec.EvidenceBytes++
			case "record-id":
				rec.ID = "request-999999"
			case "pre-usage":
				rec.Before.Requests++
			}
			if _, err := ReplayRecords(in); err == nil {
				t.Fatal("changed original observation accounting accepted")
			}
		})
	}
	t.Log("ASSERT_REPLAY_ORIGINAL_ACCOUNTING: pass")
}
