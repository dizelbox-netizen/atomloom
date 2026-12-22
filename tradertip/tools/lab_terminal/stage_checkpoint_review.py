"""Read-only explanations for a failed checkpoint, stale formula inputs and locally stopped orders."""
from pathlib import Path
import re
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_entry_scope import stage as previous, change, identity, verify

VERSION = '2a3f1afe7ce2ac8c94fb84938b7fffc23f594cefc4ec00e6436452d36e2b7912'
BUNDLE = Path(__file__).resolve().parent / 'checkpoint_review'


def stage(work, tests=False):
    verify(previous(work) == VERSION, 'Изменилась исходная сборка аналитики')
    status = work / 'web_execution_status.go'
    src = change(status.read_text(), 'case reason == closedTradePublicationPendingReason:', '''case strings.HasPrefix(reason, "cannot checkpoint executions: ") &&
        strings.HasSuffix(reason, ": no space left on device"):
        return "EXECUTION_CHECKPOINT_STORAGE_FULL"
    case reason == closedTradePublicationPendingReason:''')
    src = change(src, 'var assigned, unavailable, exits int', 'var assigned, unavailable, expired, exits int')
    src = change(src, 'unavailable += scan.Unavailable', '''unavailable += scan.Unavailable
            if row.InputsIssue == "entry_source_bar_expired" {
                for _, item := range scan.Entries {
                    if item.State == "unavailable" && item.Reason == "quote_unavailable" {
                        expired++
                    }
                }
            }''')
    status.write_text(change(src, 'unavailable, assigned))', '''unavailable, assigned))
        if expired > 0 && expired <= unavailable {
            issues = append(issues, fmt.Sprintf("из них %d · для входа нужна свежая свеча", expired))
        }'''))
    web = work / 'web_reconciliation.go'
    web.write_text(change(web.read_text(), '_ = json.NewEncoder(w).Encode(report)', '''// The engine validates the account before projection. Never send a broker
    // account number to a browser or edit the underlying evidence.
    for i := range report.Items {
        if source := report.Items[i].Observation; source != nil {
            projection := *source
            projection.AccountID = ""
            report.Items[i].Observation = &projection
        }
    }
    _ = json.NewEncoder(w).Encode(report)'''))
    inspection = work / 'engine_submission_inspection.go'
    src = change(inspection.read_text(), 'type submissionInspectionItem struct {', '''type submissionInspectionItem struct {
    LocalDisposition string `json:"localDisposition,omitempty"`''')
    src = change(src, 'item.Status = "not_found_unresolved"', '''item.Status = "not_found_unresolved"
                if item.PreflightStatus == "replayed_code_declared" {
                    item.LocalDisposition = unsentInspectionEvidence(row, preflightByID[intent.ID], account)
                }''')
    inspection.write_text(src + '\n' + (BUNDLE/'unsent.go.in').read_text())
    files = [status, web, inspection]
    if tests:
        test = work / 'checkpoint_review_test.go'
        test.write_bytes((BUNDLE/'review_test.go.in').read_bytes())
        files.append(test)
    subprocess.run(['gofmt', '-w', *files], check=True)
    ui = work / 'webui'
    for script in ('cycle_decision', 'execution_overview', 'research'):
        js = ui / 'assets' / (script + '.js')
        anchor = '    ACCOUNTING_RECONCILIATION:'
        phrase = 'На диске не хватило места для записи исполнений. Проверьте свободное место и сверьте счёт с брокером'
        src = change(js.read_text(), anchor, f"    EXECUTION_CHECKPOINT_STORAGE_FULL: '{phrase}',\n" + anchor)
        if script == 'cycle_decision':
            src = change(src, 'const key = [flowFrame(entry.minutes), reasons.get(entry.reason) || "нет причины"]',
                         '''const expired = entry.reason === "quote_unavailable" && row.inputsIssue === "entry_source_bar_expired";
          const key = [expired ? "" : flowFrame(entry.minutes), expired ? "Ждём свежую свечу для входа" : reasons.get(entry.reason) || "нет причины"]''')
        js.write_text(src)
        subprocess.run(['node', '--check', str(js)], check=True)
        count = 0
        for page in ui.glob('*.html'):
            src, n = re.subn(re.escape('/assets/'+script+'.js?v=')+r'(\d+)', lambda m: '/assets/'+script+'.js?v='+str(int(m[1])+1), page.read_text())
            if n:
                page.write_text(src)
                count += n
        verify(count > 0, 'Не найден скрипт ' + script)
    return identity(work)


if __name__ == '__main__':
    print(stage(Path(sys.argv[1]).resolve(), '--tests' in sys.argv[2:]))
