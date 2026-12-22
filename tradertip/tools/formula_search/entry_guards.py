"""Two research-only variants. Match exact source before changing any expression."""
from hashlib import sha256

SOURCES = {
    135: "f905d8db0f1bf8df95b4131093c980338102ff795dba4ebdb1c0ea4b7736e1fd",
    2052: "ab4c95e35236fe260520f535d3dbf0fa6ee4b55495b7a117147d942c843e7497",
}

def protected_entry(number, entry):
    if number not in SOURCES or sha256(entry.encode()).hexdigest() != SOURCES[number]:
        raise ValueError("unexpected entry revision")
    if number == 135:
        # A neutral directional signal cannot open either side.
        return "signal(when(std(bars.close, 24)>0," + entry[len("signal("):-1] + ",0))"
    # The fallback values cannot satisfy the respective comparisons >= .5 or <= -1.
    terms = {
        "(min(bars.open,bars.close)-bars.low)/(bars.high-bars.low)": "bars.high>bars.low",
        "(bars.close-sma(bars.close,34))/std(bars.close,34)": "std(bars.close,34)>0",
    }
    for ratio, valid in terms.items():
        if entry.count(ratio) != 1:
            raise ValueError("unexpected ratio")
        entry = entry.replace(ratio, f"when({valid},{ratio},0)")
    return entry
