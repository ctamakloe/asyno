// hidt — minimal macOS HID transport (IOKit + CoreFoundation only).
// Knows nothing about any device protocol: enumerate, open, write, read, close.
#ifndef HIDT_H
#define HIDT_H

#include <stdint.h>

#define HIDT_STR_LEN 128

typedef struct {
    uint64_t id;             // IORegistry entry ID: stable while plugged in
    uint16_t vendor_id;
    uint16_t product_id;
    uint16_t usage_page;
    uint16_t usage;
    uint32_t location_id;    // physical USB port path
    int32_t max_input_len;
    int32_t max_output_len;
    char product[HIDT_STR_LEN];
    char serial[HIDT_STR_LEN];
} hidt_info;

typedef struct hidt_dev hidt_dev;

// Return codes: 0 on success, an IOReturn (negative as int32) from IOKit, or one of:
#define HIDT_ERR_TIMEOUT   1
#define HIDT_ERR_REMOVED   2
#define HIDT_ERR_NOT_FOUND 3
#define HIDT_ERR_NOMEM     4

// Lists HID interfaces matching vendor_id/product_id (0 = any). Does not open them.
// Writes up to max entries to out; returns the total number found, or a negative IOReturn.
int32_t hidt_enumerate(uint16_t vendor_id, uint16_t product_id, hidt_info *out, int32_t max);

// Opens the interface with registry entry `id`. Input reports are queued from this
// moment on, so replies to later writes are never lost.
int32_t hidt_open(uint64_t id, hidt_dev **out);

int32_t hidt_write(hidt_dev *d, uint8_t report_id, const uint8_t *data, int32_t len);

// Waits up to timeout_ms for the next queued input report (0 = poll).
// On success returns 0 and sets *out_len.
int32_t hidt_read(hidt_dev *d, uint8_t *buf, int32_t cap, int32_t *out_len, int32_t timeout_ms);

void hidt_close(hidt_dev *d);

#endif
