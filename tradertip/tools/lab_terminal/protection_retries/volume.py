"""Apply the original 5% participation cap to the sum of fills, including buys."""
class VolumeBook:
    def __init__(self):
        self.bars = {}
        self.fills = 0

    def take(self, symbol, minute, lot, volume, quantity):
        if (not isinstance(symbol, str) or not symbol or
                any(type(n) is not int for n in (minute, lot, volume, quantity)) or
                minute % 60 or lot < 1 or quantity < 1 or quantity % lot or volume < 0):
            raise ValueError('bad volume input')
        key = symbol, minute
        prior, prev_lot, used, orders = self.bars.get(key, (volume, lot, 0, 0))
        if volume != prior or prev_lot != lot:
            raise ValueError('inconsistent minute')
        if (quantity + used)*20 > volume:
            return False
        self.bars[key] = (volume, lot, used + quantity, orders + 1)
        self.fills += 1
        return True

    def stats(self):
        return {'fills': self.fills, 'minutes': len(self.bars),
                'sharedMinutes': sum(row[-1] > 1 for row in self.bars.values()),
                'maxOrders': max((row[-1] for row in self.bars.values()), default=0)}
