"""Build an isolated simulator with the installed dashboard's actual formula compiler."""
import argparse
import os
from pathlib import Path
from runpy import run_path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory

from protocol_overlay import replace
from refresh_order import ARCHIVES, restore
from search import ROOT, file_digest, save

TOOLS = Path(__file__).resolve().parent
EXTRACT = ROOT / 'docs/ui-audit/evidence/session-policy-2026-12-15/extract.py'
BUDGET = Path('research/2026-12-14-r758-entry-budget')
REPLAY = Path('research/2026-12-14-intraday-shared-account/replay.go')


def build(tag, release, output, *, entry_study=False, pullback=False, reentry=False, daily_equity=False):
    if daily_equity and (not entry_study or pullback or reentry):
        raise ValueError("daily equity requires a plain entry study")
    if reentry and not pullback:
        raise ValueError("reentry requires the isolated pullback study")
    if pullback and not entry_study:
        raise ValueError("pullback requires the isolated entry study")
    if output.is_symlink() or output.exists() and any(output.iterdir()):
        raise ValueError('build into a fresh directory')
    output.mkdir(parents=True, exist_ok=True)
    output = output.resolve()
    env = dict(os.environ, GOPROXY='off', GOMAXPROCS='2', GOFLAGS='-p=1 -mod=readonly')
    with TemporaryDirectory() as temp:
        base = Path(temp).resolve()
        env = run_path(str(TOOLS.parent/'clean_build.py'))['build_environment'](base, env)
        archive, src = base/'dashboard', base/'src'
        restore(ARCHIVES, tag, release, archive)
        src.mkdir()
        subprocess.run([sys.executable, '-B', str(EXTRACT), str(src)], cwd=ROOT, check=True)
        # The registry hash includes the compiler source. Never change the registry
        # identifier in a saved strategy to make it compile in an older simulator.
        for name in ('internal/strategyformula', 'tools/formula_search'):
            dst = src/name
            if name == 'internal/strategyformula':
                shutil.rmtree(dst)
                shutil.copytree(archive/name, dst)
            else:
                dst.mkdir(parents=True)
        for name in ['registry.go', 'assets/strategy_atom_formulas.json',
                     'assets/strategy_atom_extensions.json', 'assets/strategy_atoms_v1.json']:
            shutil.copy2(archive/'webui'/name, src/'webui'/name)
        for name in ['overlay.py', 'budget.go.txt', 'budget_test.go.txt', 'candidates.go.txt']:
            (src/BUDGET).mkdir(parents=True, exist_ok=True)
            shutil.copy2(ROOT/BUDGET/name, src/BUDGET/name)
        tools = src/'tools/formula_search'
        for name in ['batch.go.txt','build.sh','extra.go.txt','protocol.go.txt','protocol_test.go.txt',
                     'protocol_overlay.py','order_overlay.py','order.go.txt','order_test.go.txt']:
            shutil.copy2(TOOLS/name, tools/name)
        for cmd in ('coverage', 'requirements'):
            (tools/cmd).mkdir()
            shutil.copy2(TOOLS/cmd/'main.go', tools/cmd/'main.go')
        # All source transformations are confined to this temporary copy.
        for name in ('expanded_daily.go','expanded_daily_test.go'):
            shutil.copy2(TOOLS/(name+'.txt'),src/'internal/labhistory'/name)
        previous = 'ec5301d37642f8ec0af509a2bff41d61e911f67a77c94f48974c2fe12bbb55e8'
        reader = src/'internal/formulamarket/minute_terms.go'
        reader.write_text(replace(reader.read_text(), 'reader.dailyArchive = archive',
            'prior, err := labhistory.ReadDailyArchive(root, "'+previous+'")' + """
            if err != nil { return reader, err }
            reader.dailyArchive, err = labhistory.WithEarlierDays(archive, prior)
            if err != nil { return reader, err }"""))
        subprocess.run(['go','test','-count=1','-run','^TestExpansion','./internal/labhistory'],cwd=src,env=env,check=True)
        code = (src/REPLAY).read_text()
        code = replace(code, 'type frozenSelection struct {', '''type frozenSelection struct {
    ExpandedDaily string
    RecentCalendar bool''')
        code = replace(code, 'policy := calendar.Execution', '''if !labhistory.ValidDailyPin(frozen.ExpandedDaily) {
        return nil, fmt.Errorf("missing daily source")
    }
    if frozen.RecentCalendar {
        calendar, inventory, scope, err = loadInputs(root, "late")
        if err != nil {return nil, err}
        if len(calendar.Days) != 171 || calendar.Days[0] != "2026-06-01" || calendar.Days[170] != "2026-11-30" {
            return nil, fmt.Errorf("unexpected recent calendar")
        }
        start, end := 30, 100
        if period == "late" {start, end = 100, 171}
        calendar.WarmupDays = slices.Clone(calendar.Days[start-30:start])
        calendar.Days = slices.Clone(calendar.Days[start:end])
    }
    policy := calendar.Execution''')
        code = replace(code, 'policy.DailyArchiveSHA256 = portfolioDaily',
                       'policy.DailyArchiveSHA256 = frozen.ExpandedDaily')
        (src/REPLAY).write_text(code)
        module = tools/'extra.go.txt'
        code = module.read_text()
        code = replace(code, 'pin, err := readJSON', '''if !labhistory.ValidDailyPin(frozen.ExtraCoverage) {return fmt.Errorf("missing coverage digest")}
    pin, err := readJSON''')
        code = replace(code, '"research/lab-work/formula-search/extra.json"',
                       '"research/lab-work/formula-search/expanded", frozen.ExtraCoverage+".json"')
        code = code.replace('portfolioDaily','frozen.ExpandedDaily')
        code = replace(code,'len(extra.Missing[ticker]) != 0 || ', '')
        code = replace(code, 'if added == 0 { return fmt.Errorf("missing additional ticker") }',
                       'if added == 0 { return nil }')
        module.write_text(code)
        if entry_study:
            from entry_study_overlay import patch_source
            patch_source(src)
            if daily_equity:
                # Only emit an extra field in a private diagnostic build. The
                # original Go computation and receipt hash remain unchanged.
                code = replace((src/REPLAY).read_text(), 'type armResult struct {',
                               'type armResult struct {\n    DailyEquityChanges []decimal.Decimal')
                marker = 'out.NetRub, out.WithoutBestFiveRub, out.MaxDrawdownPct ='
                (src/REPLAY).write_text(replace(code, marker, 'out.DailyEquityChanges = equity.Changes\n    '+marker))
            if pullback:
                from pullback_overlay import intraday
                intraday(src,archive)
                if reentry:
                    from reentry_overlay import install
                    install(src)
        subprocess.run(['bash','tools/formula_search/build.sh',str(base/'bin'),'--engine-order'],
                       cwd=src, env=env, check=True)
        if entry_study:
            name='reentry' if reentry else ('pullback' if pullback else 'study')
            if daily_equity:
                name='equity'
            shutil.copy2(base/'bin/replay-extra', output/name)
            save(output/(name+'-build.json'),dict(release=release,tag=tag,previousDaily=previous,
                 program=file_digest(output/name),executionAuthorized=False,validatedOOS=False))
            return
        shutil.copy2(base/'bin/replay-extra', output/'expanded')
        for cmd in ('coverage','requirements'):
            subprocess.run(['go','build','-trimpath','-o',str(output/cmd),'./tools/formula_search/'+cmd],
                           cwd=src,env=env,check=True)
        (src/'strategy-import').mkdir(exist_ok=True)
        shutil.copy2(ROOT/'strategy-import/technical-entries.json', src/'strategy-import/technical-entries.json')
        subprocess.run(['go','test','-count=1','./internal/strategyformula'],cwd=src,env=env,check=True)
        save(output/'identity.json', dict(release=release, tag=tag, previousDaily=previous,
             programs={n:file_digest(output/n) for n in ('expanded','coverage','requirements')},
             executionAuthorized=False, validatedOOS=False))


if __name__=='__main__':
    cli=argparse.ArgumentParser()
    cli.add_argument('tag')
    cli.add_argument('release')
    cli.add_argument('output',type=Path)
    cli.add_argument('--entry-study', action='store_true')
    cli.add_argument('--pullback',action='store_true')
    cli.add_argument('--reentry',action='store_true')
    cli.add_argument('--daily-equity',action='store_true')
    args=cli.parse_args()
    build(args.tag,args.release,args.output,entry_study=args.entry_study,pullback=args.pullback,reentry=args.reentry,
          daily_equity=args.daily_equity)
