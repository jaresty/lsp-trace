package inventorysuccessor

// FolderRangePrefixMax bounds retained prefix and terminal-receipt objects.
// It is a shared format constraint, including for readers on platforms that
// do not implement the Darwin frozen-range producer.
const FolderRangePrefixMax = 4 << 10
