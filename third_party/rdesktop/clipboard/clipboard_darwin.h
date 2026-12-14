#import <Foundation/Foundation.h>
#import <AppKit/NSPasteboard.h>
#import <stdbool.h>
#import <stdlib.h>
#import <string.h>

#define CLIPBOARD_TEXT 0
#define CLIPBOARD_IMAGE 1
#define CLIPBOARD_FILE 2

typedef struct {
    int kind;
    const char* mime;
    const char* name;
    const void* data;
    int size;
} ClipboardItem;

static NSPasteboard* clipboard = NULL;

void clipboard_free_items(ClipboardItem* items, int count);

void clipboard_init() {
    clipboard = [NSPasteboard generalPasteboard];
}

bool set_clipboard_text(const char* data) {
    NSString* str = [NSString stringWithUTF8String:data];
    if (str == nil) return false;
    return [clipboard setString:str forType:NSPasteboardTypeString];
}

const char* get_clipboard_text() {
    NSString* str = [clipboard stringForType:NSPasteboardTypeString];
    return [str UTF8String];
}

/* Returns an item count, 0 for no supported content, or -1 on failure.
 * The caller owns the returned array and its strings/data and must pass them
 * to clipboard_free_items. */
int clipboard_read_items(ClipboardItem** out) {
    @autoreleasepool {
    *out = NULL;
    NSInteger count = 0;
    NSString* text = [clipboard stringForType:NSPasteboardTypeString];
    NSData* image = [clipboard dataForType:NSPasteboardTypePNG];
    NSArray<NSString*>* files = [clipboard propertyListForType:NSFilenamesPboardType];
    if (text != nil) count++;
    if (image != nil) count++;
    if ([files isKindOfClass:[NSArray class]]) {
        for (id file in files) {
            if ([file isKindOfClass:[NSString class]] && [file length] > 0) count++;
        }
    }
    if (count == 0) return 0;
    ClipboardItem* items = (ClipboardItem*)calloc((size_t)count, sizeof(ClipboardItem));
    if (items == NULL) return -1;
    int index = 0;
    if (text != nil) {
        const char* value = [text UTF8String];
        if (value == NULL) { clipboard_free_items(items, index); return -1; }
        char* copy = (char*)malloc(strlen(value) + 1);
        if (copy == NULL) { clipboard_free_items(items, index); return -1; }
        strcpy(copy, value);
        items[index++] = (ClipboardItem){CLIPBOARD_TEXT, "text/plain", NULL, copy, (int)strlen(copy)};
    }
    if (image != nil) {
        void* copy = malloc([image length]);
        if (copy == NULL && [image length] > 0) { clipboard_free_items(items, index); return -1; }
        if ([image length] > 0) memcpy(copy, [image bytes], [image length]);
        items[index++] = (ClipboardItem){CLIPBOARD_IMAGE, "image/png", NULL, copy, (int)[image length]};
    }
    if ([files isKindOfClass:[NSArray class]]) {
        for (id file in files) {
            if (![file isKindOfClass:[NSString class]] || [file length] == 0) continue;
            const char* value = [file UTF8String];
            if (value == NULL) { clipboard_free_items(items, index); return -1; }
            char* copy = (char*)malloc(strlen(value) + 1);
            if (copy == NULL) { clipboard_free_items(items, index); return -1; }
            strcpy(copy, value);
            items[index++] = (ClipboardItem){CLIPBOARD_FILE, "application/octet-stream", copy, NULL, 0};
        }
    }
    *out = items;
    return index;
    }
}

void clipboard_free_items(ClipboardItem* items, int count) {
    if (items == NULL) return;
    for (int i = 0; i < count; i++) {
        free((void*)items[i].name);
        free((void*)items[i].data);
    }
    free(items);
}

bool clipboard_write_items(const char* text, const void* image, int image_size,
                           const char** names, int file_count) {
    @autoreleasepool {
    NSMutableArray<NSString*>* types = [NSMutableArray array];
    NSMutableArray* values = [NSMutableArray array];
    if (text != NULL) {
        NSString* value = [NSString stringWithUTF8String:text];
        if (value == nil) return false;
        [types addObject:NSPasteboardTypeString];
        [values addObject:value];
    }
    if (image != NULL) {
        [types addObject:NSPasteboardTypePNG];
        [values addObject:[NSData dataWithBytes:image length:(NSUInteger)image_size]];
    }
    NSMutableArray<NSString*>* paths = [NSMutableArray array];
    for (int i = 0; i < file_count; i++) {
        NSString* value = [NSString stringWithUTF8String:names[i]];
        if (value == nil) return false;
        [paths addObject:value];
    }
    if (paths.count > 0) {
        [types addObject:NSFilenamesPboardType];
        [values addObject:paths];
    }
    [clipboard clearContents];
    for (NSUInteger i = 0; i < types.count; i++) {
        NSString* type = [types objectAtIndex:i];
        id value = [values objectAtIndex:i];
        BOOL ok;
        if ([type isEqualToString:NSPasteboardTypeString]) {
            ok = [clipboard setString:(NSString*)value forType:type];
        } else if ([type isEqualToString:NSPasteboardTypePNG]) {
            ok = [clipboard setData:(NSData*)value forType:type];
        } else {
            ok = [clipboard setPropertyList:value forType:type];
        }
        if (!ok) return false;
    }
    return true;
    }
}
