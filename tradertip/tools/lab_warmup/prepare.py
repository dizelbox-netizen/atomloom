from stage import *
def run(work,nums):
    os.umask(0o077)
    assert __debug__ and not work.samefile(root) and (work/'split-evidence.json').is_file()
    ids=json.loads((root/"research/lab-work/strategy-numbers.json").read_bytes())
    sys.path.insert(0,str(root/'tools/formula_search'))
    from catalog import current_cards
    cards={n:(i,v) for i,(n,v) in current_cards().items()}
    casefile=work/"cases.json"
    selected=json.loads(casefile.read_bytes())if casefile.exists()else {}
    with closing(sqlite3.connect((root/ledger).as_uri()+'?mode=ro',uri=True))as a,closing(sqlite3.connect(work/ledger))as b:
        for name in ['specification','trial','trial_event']:
            statement=a.execute("select sql from sqlite_master where type='table' and name=?",(name,)).fetchone()[0]
            if not b.execute("select 1 from sqlite_master where type='table' and name=?",(name,)).fetchone():b.execute(statement)
        for n in nums:
            idea,version=cards[int(n)]
            card=Path("research/lab-work/strategy-ideas")/(idea+'.json')
            if not (work/card).exists():copy(root/card,work/card)
            assert (root/card).read_bytes()==(work/card).read_bytes()
            row=a.execute("select * from specification where id=?",(idea,)).fetchone()
            assert row[1]==sha(row[2])
            b.execute("insert or ignore into specification values(?,?,?,?,?,?)",row)
            selected[n]=[idea,version]
        b.commit()
    casefile.write_text(json.dumps(selected))
    original=work/'source/web_research_queue_replay.go'
    changed=original.read_text()
    match='Archive: rawdata.ProjectMinuteArchive(l.root)'
    assert changed.count(match)==1
    changed=changed.replace(match,'Archive: os.Getenv("TT_RAW")')
    target=work/'offline_replay.go'
    target.write_text(changed)
    (work/'overlay.json').write_text(json.dumps(dict(Replace={str(original):str(target),str(work/'source/validation_lab_test.go'):str(source/'integration.go.txt')})))
if __name__=="__main__":
    run(Path(sys.argv[1]).resolve(),sys.argv[2:])
