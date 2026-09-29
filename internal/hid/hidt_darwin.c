// hidt — minimal macOS HID transport. See hidt.h.
//
// Derived from the reference tool ch552key.c (IOHIDManager matching, IOHIDDeviceSetReport,
// input report callback). Difference: each open device gets its own thread running a
// CFRunLoop, because Go goroutines are not pinned to the OS thread whose run loop IOKit
// uses. Protocol-free by design: device knowledge belongs in the Go drivers.

#include "hidt.h"

#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/hid/IOHIDManager.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <sys/time.h>

#define QUEUE_CAP 32
#define REPORT_CAP 64

struct hidt_dev {
    IOHIDDeviceRef dev;
    CFRunLoopRef runloop;
    pthread_t thread;
    pthread_mutex_t mu;
    pthread_cond_t cv;
    int ready, closing, removed, exited;
    uint8_t *inbuf;
    CFIndex inbuf_len;
    uint8_t queue[QUEUE_CAP][REPORT_CAP];
    int32_t queue_len[QUEUE_CAP];
    int head, count;

    // Writes are performed on the run-loop thread, as in ch552key.c, where
    // IOHIDDeviceSetReport and input delivery share one thread. Calling SetReport from
    // another thread while the run loop delivers input intermittently failed with
    // kIOReturnError on the 5131:2019 button.
    pthread_mutex_t write_mu; // one write in flight
    CFRunLoopSourceRef write_src;
    const uint8_t *w_data;
    int32_t w_len;
    uint8_t w_report_id;
    int w_pending, w_done;
    IOReturn w_result;
};

static int get_int(IOHIDDeviceRef dev, CFStringRef key) {
    CFTypeRef ref = IOHIDDeviceGetProperty(dev, key);
    int v = 0;
    if (ref && CFGetTypeID(ref) == CFNumberGetTypeID())
        CFNumberGetValue((CFNumberRef)ref, kCFNumberIntType, &v);
    return v;
}

static void get_str(IOHIDDeviceRef dev, CFStringRef key, char *out) {
    out[0] = 0;
    CFTypeRef ref = IOHIDDeviceGetProperty(dev, key);
    if (ref && CFGetTypeID(ref) == CFStringGetTypeID())
        CFStringGetCString((CFStringRef)ref, out, HIDT_STR_LEN, kCFStringEncodingUTF8);
}

static void dict_set_int(CFMutableDictionaryRef d, CFStringRef key, int value) {
    CFNumberRef n = CFNumberCreate(NULL, kCFNumberIntType, &value);
    CFDictionarySetValue(d, key, n);
    CFRelease(n);
}

int32_t hidt_enumerate(uint16_t vendor_id, uint16_t product_id, hidt_info *out, int32_t max) {
    IOHIDManagerRef mgr = IOHIDManagerCreate(kCFAllocatorDefault, kIOHIDOptionsTypeNone);
    if (!mgr) return HIDT_ERR_NOMEM;
    CFMutableDictionaryRef match = CFDictionaryCreateMutable(
        NULL, 0, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    if (vendor_id) dict_set_int(match, CFSTR(kIOHIDVendorIDKey), vendor_id);
    if (product_id) dict_set_int(match, CFSTR(kIOHIDProductIDKey), product_id);
    IOHIDManagerSetDeviceMatching(mgr, match);
    CFRelease(match);

    // Copying devices does not open them, so no Input Monitoring prompt for keyboards.
    CFSetRef set = IOHIDManagerCopyDevices(mgr);
    int32_t total = 0;
    if (set) {
        CFIndex n = CFSetGetCount(set);
        const void **devs = malloc(sizeof *devs * (n ? n : 1));
        CFSetGetValues(set, devs);
        for (CFIndex i = 0; i < n; i++, total++) {
            if (total >= max) continue;
            IOHIDDeviceRef dev = (IOHIDDeviceRef)devs[i];
            hidt_info *info = &out[total];
            memset(info, 0, sizeof *info);
            IORegistryEntryGetRegistryEntryID(IOHIDDeviceGetService(dev), &info->id);
            info->vendor_id = get_int(dev, CFSTR(kIOHIDVendorIDKey));
            info->product_id = get_int(dev, CFSTR(kIOHIDProductIDKey));
            info->usage_page = get_int(dev, CFSTR(kIOHIDPrimaryUsagePageKey));
            info->usage = get_int(dev, CFSTR(kIOHIDPrimaryUsageKey));
            info->location_id = get_int(dev, CFSTR(kIOHIDLocationIDKey));
            info->max_input_len = get_int(dev, CFSTR(kIOHIDMaxInputReportSizeKey));
            info->max_output_len = get_int(dev, CFSTR(kIOHIDMaxOutputReportSizeKey));
            get_str(dev, CFSTR(kIOHIDProductKey), info->product);
            get_str(dev, CFSTR(kIOHIDSerialNumberKey), info->serial);
        }
        free(devs);
        CFRelease(set);
    }
    CFRelease(mgr);
    return total;
}

static void on_input(void *ctx, IOReturn result, void *sender, IOHIDReportType type,
                     uint32_t report_id, uint8_t *report, CFIndex len) {
    (void)result; (void)sender; (void)type; (void)report_id;
    hidt_dev *d = ctx;
    pthread_mutex_lock(&d->mu);
    if (d->count == QUEUE_CAP) { // full: drop the oldest
        d->head = (d->head + 1) % QUEUE_CAP;
        d->count--;
    }
    int slot = (d->head + d->count) % QUEUE_CAP;
    int32_t n = len > REPORT_CAP ? REPORT_CAP : (int32_t)len;
    memcpy(d->queue[slot], report, n);
    d->queue_len[slot] = n;
    d->count++;
    pthread_cond_broadcast(&d->cv);
    pthread_mutex_unlock(&d->mu);
}

static void on_removed(void *ctx, IOReturn result, void *sender) {
    (void)result; (void)sender;
    hidt_dev *d = ctx;
    pthread_mutex_lock(&d->mu);
    d->removed = 1;
    pthread_cond_broadcast(&d->cv);
    pthread_mutex_unlock(&d->mu);
}

// Runs on the run-loop thread when hidt_write signals write_src.
static void perform_write(void *info) {
    hidt_dev *d = info;
    pthread_mutex_lock(&d->mu);
    if (!d->w_pending) {
        pthread_mutex_unlock(&d->mu);
        return;
    }
    const uint8_t *data = d->w_data;
    int32_t len = d->w_len;
    uint8_t report_id = d->w_report_id;
    pthread_mutex_unlock(&d->mu);

    IOReturn r = IOHIDDeviceSetReport(d->dev, kIOHIDReportTypeOutput, report_id, data, len);

    pthread_mutex_lock(&d->mu);
    d->w_result = r;
    d->w_pending = 0;
    d->w_done = 1;
    pthread_cond_broadcast(&d->cv);
    pthread_mutex_unlock(&d->mu);
}

static void *run_loop_thread(void *arg) {
    hidt_dev *d = arg;
    IOHIDDeviceRegisterInputReportCallback(d->dev, d->inbuf, d->inbuf_len, on_input, d);
    IOHIDDeviceRegisterRemovalCallback(d->dev, on_removed, d);
    IOHIDDeviceScheduleWithRunLoop(d->dev, CFRunLoopGetCurrent(), kCFRunLoopDefaultMode);
    CFRunLoopSourceContext ctx = {.version = 0, .info = d, .perform = perform_write};
    d->write_src = CFRunLoopSourceCreate(kCFAllocatorDefault, 0, &ctx);
    CFRunLoopAddSource(CFRunLoopGetCurrent(), d->write_src, kCFRunLoopDefaultMode);

    pthread_mutex_lock(&d->mu);
    d->runloop = CFRunLoopGetCurrent();
    d->ready = 1;
    pthread_cond_broadcast(&d->cv);
    pthread_mutex_unlock(&d->mu);

    for (;;) {
        pthread_mutex_lock(&d->mu);
        int closing = d->closing;
        pthread_mutex_unlock(&d->mu);
        if (closing) break;
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, 1.0, false);
    }

    CFRunLoopSourceInvalidate(d->write_src);
    CFRelease(d->write_src);
    IOHIDDeviceUnscheduleFromRunLoop(d->dev, CFRunLoopGetCurrent(), kCFRunLoopDefaultMode);
    IOHIDDeviceRegisterInputReportCallback(d->dev, d->inbuf, d->inbuf_len, NULL, NULL);
    IOHIDDeviceRegisterRemovalCallback(d->dev, NULL, NULL);

    pthread_mutex_lock(&d->mu);
    d->exited = 1; // a write still pending now will never run
    pthread_cond_broadcast(&d->cv);
    pthread_mutex_unlock(&d->mu);
    return NULL;
}

int32_t hidt_open(uint64_t id, hidt_dev **out) {
    *out = NULL;
    io_service_t svc = IOServiceGetMatchingService(kIOMainPortDefault, IORegistryEntryIDMatching(id));
    if (!svc) return HIDT_ERR_NOT_FOUND;
    IOHIDDeviceRef dev = IOHIDDeviceCreate(kCFAllocatorDefault, svc);
    IOObjectRelease(svc);
    if (!dev) return HIDT_ERR_NOT_FOUND;

    IOReturn r = IOHIDDeviceOpen(dev, kIOHIDOptionsTypeNone);
    if (r != kIOReturnSuccess) {
        CFRelease(dev);
        return (int32_t)r;
    }

    int max_in = get_int(dev, CFSTR(kIOHIDMaxInputReportSizeKey));
    CFIndex inbuf_len = max_in > 0 ? max_in : REPORT_CAP;
    hidt_dev *d = calloc(1, sizeof *d);
    uint8_t *inbuf = calloc(1, inbuf_len);
    if (!d || !inbuf) {
        IOHIDDeviceClose(dev, kIOHIDOptionsTypeNone);
        CFRelease(dev);
        free(d);
        free(inbuf);
        return HIDT_ERR_NOMEM;
    }
    d->inbuf = inbuf;
    d->inbuf_len = inbuf_len;
    d->dev = dev;
    pthread_mutex_init(&d->mu, NULL);
    pthread_mutex_init(&d->write_mu, NULL);
    pthread_cond_init(&d->cv, NULL);
    pthread_create(&d->thread, NULL, run_loop_thread, d);

    // Don't return until callbacks are registered, so no reply can be missed.
    pthread_mutex_lock(&d->mu);
    while (!d->ready) pthread_cond_wait(&d->cv, &d->mu);
    pthread_mutex_unlock(&d->mu);
    *out = d;
    return 0;
}

int32_t hidt_write(hidt_dev *d, uint8_t report_id, const uint8_t *data, int32_t len) {
    pthread_mutex_lock(&d->write_mu);
    pthread_mutex_lock(&d->mu);
    if (d->removed || d->exited) {
        pthread_mutex_unlock(&d->mu);
        pthread_mutex_unlock(&d->write_mu);
        return HIDT_ERR_REMOVED;
    }
    d->w_data = data;
    d->w_len = len;
    d->w_report_id = report_id;
    d->w_pending = 1;
    d->w_done = 0;
    CFRunLoopSourceSignal(d->write_src);
    CFRunLoopWakeUp(d->runloop);
    // Wait for the run-loop thread even if the device is removed meanwhile: it may be
    // reading `data`, which belongs to the caller.
    while (!d->w_done && !d->exited) pthread_cond_wait(&d->cv, &d->mu);
    int32_t rc;
    if (d->w_done) {
        rc = d->w_result == kIOReturnSuccess ? 0 : (int32_t)d->w_result;
    } else {
        d->w_pending = 0;
        rc = HIDT_ERR_REMOVED;
    }
    pthread_mutex_unlock(&d->mu);
    pthread_mutex_unlock(&d->write_mu);
    return rc;
}

int32_t hidt_read(hidt_dev *d, uint8_t *buf, int32_t cap, int32_t *out_len, int32_t timeout_ms) {
    struct timeval now;
    gettimeofday(&now, NULL);
    struct timespec deadline;
    long long ns = (long long)now.tv_usec * 1000 + (long long)timeout_ms * 1000000;
    deadline.tv_sec = now.tv_sec + ns / 1000000000;
    deadline.tv_nsec = ns % 1000000000;

    pthread_mutex_lock(&d->mu);
    while (d->count == 0 && !d->removed) {
        if (pthread_cond_timedwait(&d->cv, &d->mu, &deadline) != 0) break;
    }
    int32_t rc;
    if (d->count > 0) {
        int32_t n = d->queue_len[d->head];
        if (n > cap) n = cap;
        memcpy(buf, d->queue[d->head], n);
        *out_len = n;
        d->head = (d->head + 1) % QUEUE_CAP;
        d->count--;
        rc = 0;
    } else {
        rc = d->removed ? HIDT_ERR_REMOVED : HIDT_ERR_TIMEOUT;
    }
    pthread_mutex_unlock(&d->mu);
    return rc;
}

void hidt_close(hidt_dev *d) {
    if (!d) return;
    pthread_mutex_lock(&d->mu);
    d->closing = 1;
    CFRunLoopRef rl = d->runloop;
    pthread_mutex_unlock(&d->mu);
    CFRunLoopStop(rl);
    pthread_join(d->thread, NULL);
    IOHIDDeviceClose(d->dev, kIOHIDOptionsTypeNone);
    CFRelease(d->dev);
    pthread_cond_destroy(&d->cv);
    pthread_mutex_destroy(&d->write_mu);
    pthread_mutex_destroy(&d->mu);
    free(d->inbuf);
    free(d);
}
