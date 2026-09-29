// ch552key — program the 5131:2019 CH552 macro-key controller from macOS.
//
// Protocol (from github.com/TabbycatPie/CustomKeyboard firmware, usar/main.c):
//   host -> device: 64-byte output report on the vendor interface (usage page 0xFF00),
//                   byte 0 = command, bytes 1.. = data. Each command is written to
//                   DataFlash immediately, so mappings survive unplugging.
//   device -> host: 64-byte input report, ACK = 55 55 55 <cmd>.
//
// The board scans 10 GPIO key slots; a single-button unit uses one of them. We write the
// same key to every slot and clear the modifier/macro/mouse/media tables so only a plain
// key remains. Plain keys are held for as long as the button is held (unlike macros,
// which tap), which is what hold-to-talk needs.
//
// Build: clang -O2 -Wall -o ch552key ch552key.c -framework IOKit -framework CoreFoundation

#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/hid/IOHIDManager.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

#define VID 0x5131
#define PID 0x2019
#define VENDOR_USAGE_PAGE 0xFF00
#define REPORT_LEN 64
#define KEY_SLOTS 10

enum {
    CMD_KEY_CODE = 0x01,       // 10 bytes: HID keyboard usage per slot
    CMD_MODIFIERS = 0x02,      // 10 bytes: modifier bitmask per slot
    CMD_MACRO_FLAGS = 0x03,    // 2 bytes: hi, lo bitmask of macro slots
    CMD_MACRO_SPLIT = 0x04,    // 11 bytes
    CMD_MACRO_MODS = 0x05,     // 10 bytes
    CMD_MACRO_MOD_IDX = 0x06,  // 10 bytes
    CMD_MACRO_KEYS = 0x07,     // 34 bytes
    CMD_MOUSE = 0x08,          // 10 bytes
    CMD_MEDIA = 0x09,          // 10 bytes
    CMD_MACRO_DELAY = 0x0a,    // 10 bytes
    CMD_MACRO_DELAY_IDX = 0x0b,// 10 bytes
    CMD_ACK_TEST = 0x0c,
    CMD_VERSION = 0x0d,
};

static uint8_t in_buf[REPORT_LEN];
static uint8_t last_report[REPORT_LEN];
static volatile int got_report;

static void on_input(void *ctx, IOReturn res, void *sender, IOHIDReportType type,
                     uint32_t id, uint8_t *report, CFIndex len) {
    (void)ctx; (void)res; (void)sender; (void)type; (void)id;
    memset(last_report, 0, sizeof last_report);
    memcpy(last_report, report, len > REPORT_LEN ? REPORT_LEN : (size_t)len);
    got_report = 1;
}

static void dict_set_int(CFMutableDictionaryRef d, CFStringRef key, int value) {
    CFNumberRef n = CFNumberCreate(NULL, kCFNumberIntType, &value);
    CFDictionarySetValue(d, key, n);
    CFRelease(n);
}

static IOHIDDeviceRef open_device(IOHIDManagerRef mgr) {
    CFMutableDictionaryRef match = CFDictionaryCreateMutable(
        NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    dict_set_int(match, CFSTR(kIOHIDVendorIDKey), VID);
    dict_set_int(match, CFSTR(kIOHIDProductIDKey), PID);
    // Only the vendor interface — the keyboard interfaces would need Input Monitoring.
    dict_set_int(match, CFSTR(kIOHIDPrimaryUsagePageKey), VENDOR_USAGE_PAGE);
    IOHIDManagerSetDeviceMatching(mgr, match);
    CFRelease(match);

    IOReturn r = IOHIDManagerOpen(mgr, kIOHIDOptionsTypeNone);
    if (r != kIOReturnSuccess) {
        fprintf(stderr, "IOHIDManagerOpen failed: 0x%08x\n", r);
        return NULL;
    }
    CFSetRef set = IOHIDManagerCopyDevices(mgr);
    if (!set || CFSetGetCount(set) == 0) {
        fprintf(stderr, "No %04x:%04x device with a vendor HID interface found. Is it plugged in?\n",
                VID, PID);
        if (set) CFRelease(set);
        return NULL;
    }
    if (CFSetGetCount(set) > 1)
        fprintf(stderr, "warning: %ld matching devices; using the first. Unplug the others.\n",
                (long)CFSetGetCount(set));
    CFIndex count = CFSetGetCount(set);
    const void **devs = malloc(sizeof *devs * count);
    CFSetGetValues(set, devs); // writes all `count` entries
    IOHIDDeviceRef dev = (IOHIDDeviceRef)devs[0]; // still retained by the manager
    free(devs);
    CFRelease(set);
    return dev;
}

// Send one command frame; wait up to timeout for any input report. Returns 1 if a report
// arrived (copied into last_report), 0 on timeout, -1 on write error.
static int transact(IOHIDDeviceRef dev, const uint8_t *frame, double timeout) {
    got_report = 0;
    IOReturn r = IOHIDDeviceSetReport(dev, kIOHIDReportTypeOutput, 0, frame, REPORT_LEN);
    if (r != kIOReturnSuccess) {
        fprintf(stderr, "write of cmd 0x%02x failed: 0x%08x\n", frame[0], r);
        return -1;
    }
    CFAbsoluteTime deadline = CFAbsoluteTimeGetCurrent() + timeout;
    while (!got_report && CFAbsoluteTimeGetCurrent() < deadline)
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, true);
    return got_report;
}

static int is_ack(uint8_t cmd) {
    return last_report[0] == 0x55 && last_report[1] == 0x55 && last_report[2] == 0x55 &&
           last_report[3] == cmd;
}

static int send_cmd(IOHIDDeviceRef dev, uint8_t cmd, const uint8_t *data, size_t n) {
    uint8_t frame[REPORT_LEN] = {0};
    frame[0] = cmd;
    if (n) memcpy(frame + 1, data, n);
    int r = transact(dev, frame, 1.0);
    if (r <= 0 || !is_ack(cmd)) {
        fprintf(stderr, "cmd 0x%02x: %s\n", cmd,
                r < 0 ? "write failed" : r == 0 ? "no ACK (timeout)" : "unexpected reply");
        return 0;
    }
    return 1;
}

static int probe(IOHIDDeviceRef dev) {
    uint8_t frame[REPORT_LEN];
    memset(frame, 0x05, sizeof frame); // mirrors the Qt app's test frame
    frame[0] = CMD_ACK_TEST;
    int r = transact(dev, frame, 1.0);
    if (r <= 0 || !is_ack(CMD_ACK_TEST)) {
        fprintf(stderr, "ACK test failed (%s). This firmware may not speak the CustomKeyboard "
                        "protocol; not writing anything.\n",
                r < 0 ? "write error" : r == 0 ? "timeout" : "unexpected reply");
        if (r > 0) {
            fprintf(stderr, "reply:");
            for (int i = 0; i < 8; i++) fprintf(stderr, " %02x", last_report[i]);
            fprintf(stderr, "\n");
        }
        return 0;
    }
    printf("ACK test: ok (55 55 55 0c)\n");

    memset(frame, 0, sizeof frame);
    frame[0] = CMD_VERSION;
    r = transact(dev, frame, 0.5);
    printf("firmware: %s\n", r > 0 && last_report[0] == 0x01 ? "new (v1)" : "old (v0)");
    return 1;
}

static int program_key(IOHIDDeviceRef dev, uint8_t usage) {
    uint8_t keys[KEY_SLOTS], zeros[34] = {0};
    memset(keys, usage, sizeof keys);

    // Clear everything that could fire alongside or instead of the plain key first,
    // then set the key codes last so a partial failure leaves no stray mapping behind.
    struct { uint8_t cmd; size_t n; } clears[] = {
        {CMD_MACRO_FLAGS, 2},   {CMD_MODIFIERS, 10},  {CMD_MOUSE, 10},
        {CMD_MEDIA, 10},        {CMD_MACRO_SPLIT, 11},{CMD_MACRO_MODS, 10},
        {CMD_MACRO_MOD_IDX, 10},{CMD_MACRO_DELAY, 10},{CMD_MACRO_DELAY_IDX, 10},
        {CMD_MACRO_KEYS, 34},
    };
    for (size_t i = 0; i < sizeof clears / sizeof *clears; i++)
        if (!send_cmd(dev, clears[i].cmd, zeros, clears[i].n)) return 0;
    if (!send_cmd(dev, CMD_KEY_CODE, keys, sizeof keys)) return 0;
    return 1;
}

// HID keyboard usages (USB HID Usage Tables §10). F1–F12 = 0x3a–0x45, F13–F24 = 0x68–0x73.
static int parse_key(const char *s, uint8_t *out) {
    if ((s[0] == 'F' || s[0] == 'f') && s[1]) {
        char *end;
        long n = strtol(s + 1, &end, 10);
        if (*end == 0 && n >= 1 && n <= 24) {
            *out = n <= 12 ? 0x3a + (n - 1) : 0x68 + (n - 13);
            return 1;
        }
    }
    if (strncasecmp(s, "0x", 2) == 0) {
        char *end;
        long n = strtol(s, &end, 16);
        if (*end == 0 && n > 0 && n <= 0xff) {
            *out = (uint8_t)n;
            return 1;
        }
    }
    return 0;
}

static void usage(void) {
    fprintf(stderr,
            "usage: ch552key probe          check the device speaks the protocol (no writes)\n"
            "       ch552key set <key>      map the button to <key>, e.g. F13 or 0x68\n");
}

int main(int argc, char **argv) {
    if (argc < 2) { usage(); return 2; }
    int do_set = strcmp(argv[1], "set") == 0;
    if (!do_set && strcmp(argv[1], "probe") != 0) { usage(); return 2; }
    uint8_t key = 0;
    if (do_set && (argc != 3 || !parse_key(argv[2], &key))) { usage(); return 2; }

    IOHIDManagerRef mgr = IOHIDManagerCreate(NULL, kIOHIDOptionsTypeNone);
    IOHIDDeviceRef dev = open_device(mgr);
    if (!dev) return 1;
    IOHIDDeviceScheduleWithRunLoop(dev, CFRunLoopGetCurrent(), kCFRunLoopDefaultMode);
    IOHIDDeviceRegisterInputReportCallback(dev, in_buf, sizeof in_buf, on_input, NULL);

    int ok = probe(dev);
    if (ok && do_set) {
        ok = program_key(dev, key);
        if (ok) printf("programmed all %d key slots to HID usage 0x%02x (%s). "
                       "Replug the device to confirm it persisted.\n",
                       KEY_SLOTS, key, argv[2]);
    }
    IOHIDManagerClose(mgr, kIOHIDOptionsTypeNone);
    return ok ? 0 : 1;
}
