//go:build manor_recovery

package world

// A four-slot binary cannot safely write ten-slot saves. The recovery
// build keeps all ten records, booked wars, settlements and login exits.
// Only new claims and challenges revert to the original four villages.
const manorApplications = 4
