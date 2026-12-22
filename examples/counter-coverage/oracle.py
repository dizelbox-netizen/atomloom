"""Independent exact integer reference for synthetic saved counter coverage."""
from collections import Counter, defaultdict

MAX = (1 << 63) - 1
MIN = -MAX - 1


def sample(series, at, generation, value):
    return dict(series=series, at=at, generation=generation, value=value)


def reference(data):
    groups, delta_lists, events = defaultdict(Counter), defaultdict(list), []
    prior = {}
    for s in data["samples"]:
        name, at, generation, value = (s[k] for k in ("series", "at", "generation", "value"))
        stamp = delta = None
        status = "baseline"
        if name in prior:
            stamp, earlier_generation, earlier_value = prior[name]
            assert stamp < at and earlier_generation <= generation
            if generation > earlier_generation:
                status = "reset"
            else:
                assert value >= earlier_value
                if at - stamp <= data["max_gap"]:
                    status, delta = "observed", value - earlier_value
                    delta_lists[name].append(delta)
                else:
                    status = "gap"
        prior[name] = at, generation, value
        groups[name][status] += 1
        events.append(dict(series=name, at=at, previous_at=stamp, status=status, delta=delta))
    reports = []
    for name, counts in groups.items():
        total = sum(delta_lists[name])
        if total > MAX:
            raise OverflowError("observed deltas exceed int64")
        reports.append(dict(series=name, sample_count=sum(counts.values()),
                            observed_delta_sum=total,
                            **{s+"_count": counts[s] for s in ("baseline","reset","gap","observed")}))
    return dict(intervals=events, coverage=reports)


MAIN = dict(max_gap=2, samples=[
    sample("pump-A", -2, 0, 2), sample("pump-B", 0, 0, 9),
    sample("pump-A", 0, 0, 8), sample("pump-C", 0, 0, 8),
    sample("pump-B", 8, 1, 2), sample("pump-A", 4, 0, 80),
    sample("pump-A", 5, 0, 83), sample("pump-B", 9, 1, 2),
])
SIGNED = dict(max_gap=MAX, samples=[
    sample("extreme", MIN, 0, 0), sample("separate", MIN, 0, 0),
    sample("extreme", -1, 0, MAX), sample("separate", MAX, 0, 1),
])
OVERFLOW = dict(max_gap=2, samples=[
    sample("good-first", 0, 0, 0), sample("check", 0, 0, 0),
    sample("good-first", 1, 0, 7), sample("check", 1, 0, MAX),
    sample("check", 2, 1, 0), sample("check", 3, 1, 1),
])
