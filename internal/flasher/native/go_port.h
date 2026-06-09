#pragma once

#include <stdint.h>

#include "esflash_port.h"

#ifdef __cplusplus
extern "C" {
#endif

typedef struct {
    esp_loader_port_t port;
    uintptr_t handle;
    uint32_t baudrate;
    esflash_reset_mode_t reset_mode;
    int64_t time_end;
} esf_go_port_t;

void esf_go_port_init(esf_go_port_t *port, uintptr_t handle, uint32_t baudrate,
                      esflash_reset_mode_t reset_mode);

#ifdef __cplusplus
}
#endif
