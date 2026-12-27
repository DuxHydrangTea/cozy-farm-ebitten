"""Independent expectation helpers; not production clock or balance.

All time inputs come from the case table.  Real-time durations are integer
seconds. No game implementation is imported.
"""
from fractions import Fraction as F
from datetime import datetime, timedelta, timezone

UTC = timezone.utc

def elapsed_forward(cursor: datetime, observed: datetime) -> int:
    if cursor.tzinfo is None or observed.tzinfo is None:
        raise ValueError("aware UTC instants required")
    return max(0, int((observed.astimezone(UTC) - cursor.astimezone(UTC)).total_seconds()))

def annual_left(growth: F, duration: int) -> F:
    if not 0 <= growth <= 1 or duration <= 0:
        raise ValueError("invalid phase")
    return (1-growth)*duration

def orchard_left(growth: F, first: int, recurring: int) -> F:
    """For a first cycle containing canopy + fruit and a separate fruit cycle."""
    if not 0 <= growth <= 1 or not 0 < recurring <= first:
        raise ValueError("invalid phase/durations")
    boundary = F(4, 5)
    if growth < boundary:
        return (first-recurring)*(1-growth/boundary)+recurring
    return recurring*(1-growth)/(1-boundary)

def periodic_due(first_due: int, observed: int, duration: int, food: int,
                 units_per_success: int, capacity: int, stored: int):
    """Single producer, no debt, consume one ration per successful cycle.
    Does not model shared silo allocation or price/yield balancing."""
    if duration <= 0 or min(first_due, observed, food, capacity, stored) < 0 or stored>capacity or units_per_success<=0:
        raise ValueError("invalid event state")
    due = 0 if observed < first_due else (observed-first_due)//duration+1
    completed=0
    for _ in range(due):
        if food and stored<capacity:
            food-=1
            stored=min(capacity, stored+units_per_success)
            completed+=1
    return first_due+due*duration, food, stored, completed

def civil_dawns(start: datetime, end: datetime, offset_hours: int):
    """Open/closed interval (start,end]; date and offset fixed by farm."""
    z=timezone(timedelta(hours=offset_hours))
    if end <= start:
        return []
    d=start.astimezone(z).replace(hour=6,minute=0,second=0,microsecond=0)
    if d <= start: d+=timedelta(days=1)
    result=[]
    while d<=end:
        result.append(d.astimezone(UTC));d+=timedelta(days=1)
    return result

if __name__ == "__main__":
    five=5*3600
    assert annual_left(F(0),five)==18000
    assert annual_left(F(1,2),five)==9000
    assert annual_left(F(1),five)==0
    assert orchard_left(F(4,5),24*3600,6*3600)==21600
    assert orchard_left(F(799999,1000000),24*3600,6*3600)>21600
    assert orchard_left(F(800001,1000000),24*3600,6*3600)<21600
    assert orchard_left(F(1),24*3600,6*3600)==0
    assert periodic_due(21600,86400,21600,2,1,3,0)==(108000,0,2,2)
    assert periodic_due(21600,86400,21600,8,1,3,3)==(108000,8,3,0)
    assert periodic_due(21600,21599,21600,8,1,3,0)==(21600,8,0,0)
    dawn=datetime(2026,12,28,23,0,tzinfo=UTC) # 06:00 ICT following calendar day
    assert civil_dawns(dawn-timedelta(seconds=1),dawn,7)==[dawn]
    assert civil_dawns(dawn,dawn+timedelta(seconds=1),7)==[]
    assert elapsed_forward(dawn,dawn-timedelta(hours=1))==0
    assert elapsed_forward(dawn,dawn+timedelta(hours=5))==18000
    print("Independent candidate expectations: 14 checks PASS (not V10 execution).")
