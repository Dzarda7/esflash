#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#include "esp_loader.h"

#ifdef __cplusplus
extern "C" {
#endif

#define ESF_BRIDGE_OK 0
#define ESF_BRIDGE_ERR_ALLOC -1
#define ESF_BRIDGE_ERR_PARAM -2

typedef struct {
    int target;
    uint8_t mac[6];
    uint32_t flash_size;
    bool flash_size_ok;
    bool security_info_ok;
    bool secure_boot_enabled;
    bool secure_boot_aggressive_revoke_enabled;
    bool secure_download_mode_enabled;
    bool flash_encryption_enabled;
    bool jtag_software_disabled;
    bool jtag_hardware_disabled;
    bool usb_disabled;
} esf_chip_info_t;

int esf_loader_init(const char *device, uint32_t baud, int reset_mode);
int esf_loader_init_go(uintptr_t handle, uint32_t baud, int reset_mode);
void esf_loader_deinit(void);
esp_loader_t *esf_loader(void);

int esf_chip_info(esp_loader_t *loader, esf_chip_info_t *out);
int esf_flash_deflate_finish_with_timeout(esp_loader_t *loader, uint32_t timeout_ms);

#ifdef __cplusplus
}
#endif
