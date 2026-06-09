#pragma once

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

#define ESF_BRIDGE_OK 0
#define ESF_BRIDGE_ERR_ALLOC -1
#define ESF_BRIDGE_ERR_PARAM -2

typedef struct esf_session esf_session_t;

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

int esf_session_new(const char *device, uint32_t baud, int reset_mode, esf_session_t **out);
void esf_session_free(esf_session_t *session);
int esf_session_connect(esf_session_t *session, bool use_stub, uint32_t after_baud,
                        uint32_t timeout_ms, int32_t attempts);
int esf_session_reset(esf_session_t *session);

int esf_chip_info(esf_session_t *session, esf_chip_info_t *out);
int esf_flash_start(esf_session_t *session, uint32_t address, uint32_t image_size,
                    uint32_t block_size, bool skip_verify);
int esf_flash_write(esf_session_t *session, const void *payload, uint32_t size);
int esf_flash_finish(esf_session_t *session);
int esf_flash_deflate_start(esf_session_t *session, uint32_t address, uint32_t image_size,
                            uint32_t compressed_size, uint32_t block_size);
int esf_flash_deflate_write(esf_session_t *session, void *payload, uint32_t size);
int esf_flash_deflate_finish(esf_session_t *session);
int esf_flash_verify_md5(esf_session_t *session, uint32_t address, uint32_t size,
                         const uint8_t *expected_md5);
int esf_flash_read(esf_session_t *session, uint8_t *buffer, uint32_t address, uint32_t size);
int esf_flash_erase(esf_session_t *session);
int esf_flash_erase_region(esf_session_t *session, uint32_t address, uint32_t size);
int esf_load_ram(esf_session_t *session, const uint8_t *image, uint32_t size);
int esf_read_register(esf_session_t *session, uint32_t address, uint32_t *value);
int esf_write_register(esf_session_t *session, uint32_t address, uint32_t value);

#ifdef __cplusplus
}
#endif
