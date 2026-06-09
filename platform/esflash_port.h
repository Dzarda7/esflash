/*
 * SPDX-License-Identifier: Apache-2.0
 */

#pragma once

#include <stdbool.h>
#include <stdint.h>

#include "esp_loader_io.h"

#ifdef __cplusplus
extern "C" {
#endif

struct serial;

typedef enum {
    ESFLASH_RESET_DTR_RTS = 0,
    ESFLASH_RESET_NONE = 1,
} esflash_reset_mode_t;

typedef struct {
    esp_loader_port_t port;
    const char *device;
    uint32_t baudrate;
    esflash_reset_mode_t reset_mode;

    struct serial *_serial;
    int64_t _time_end;
    bool _is_usb_jtag;
} esflash_port_t;

extern const esp_loader_port_ops_t esflash_port_ops;
const esp_loader_port_ops_t *esflash_port_ops_get(void);

#ifdef __cplusplus
}
#endif
