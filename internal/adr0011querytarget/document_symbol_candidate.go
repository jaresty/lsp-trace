package adr0011querytarget

import ()

type Position struct{ Line, Character uint32 }

type Range struct{ Start, End Position }
