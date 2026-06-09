#include "esf_bridge.h"

#include <stdlib.h>
#include <string.h>

#include "esp_loader.h"
#include "esflash_port.h"

#define ESF_RAM_BLOCK 0x1800

struct esf_session {
    esp_loader_t loader;
    esflash_port_t port;
    esp_loader_flash_cfg_t flash_cfg;
    esp_loader_flash_deflate_cfg_t deflate_cfg;
    char *device;
};

static char *copy_string(const char *src)
{
    if (src == NULL) {
        return NULL;
    }
    size_t len = strlen(src) + 1;
    char *dst = (char *)malloc(len);
    if (dst == NULL) {
        return NULL;
    }
    memcpy(dst, src, len);
    return dst;
}

int esf_session_new(const char *device, uint32_t baud, int reset_mode, esf_session_t **out)
{
    if (device == NULL || out == NULL || baud == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    esf_session_t *session = (esf_session_t *)calloc(1, sizeof(esf_session_t));
    if (session == NULL) {
        return ESF_BRIDGE_ERR_ALLOC;
    }

    session->device = copy_string(device);
    if (session->device == NULL) {
        free(session);
        return ESF_BRIDGE_ERR_ALLOC;
    }

    esflash_reset_mode_t mode = ESFLASH_RESET_DTR_RTS;
    if (reset_mode == 1) {
        mode = ESFLASH_RESET_NONE;
    } else if (reset_mode != 0) {
        free(session->device);
        free(session);
        return ESF_BRIDGE_ERR_PARAM;
    }

    session->port.port.ops = &esflash_port_ops;
    session->port.device = session->device;
    session->port.baudrate = baud;
    session->port.reset_mode = mode;

    esp_loader_error_t err = esp_loader_init_serial(&session->loader, &session->port.port);
    if (err != ESP_LOADER_SUCCESS) {
        free(session->device);
        free(session);
        return err;
    }

    *out = session;
    return ESF_BRIDGE_OK;
}

void esf_session_free(esf_session_t *session)
{
    if (session == NULL) {
        return;
    }
    esp_loader_deinit(&session->loader);
    free(session->device);
    free(session);
}

int esf_session_connect(esf_session_t *session, bool use_stub, uint32_t after_baud,
                        uint32_t timeout_ms, int32_t attempts)
{
    if (session == NULL || attempts <= 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    esp_loader_connect_args_t args = {
        .sync_timeout = timeout_ms,
        .trials = attempts,
    };

    esp_loader_error_t err = use_stub
        ? esp_loader_connect_with_stub(&session->loader, &args)
        : esp_loader_connect(&session->loader, &args);
    if (err != ESP_LOADER_SUCCESS) {
        return err;
    }

    if (after_baud != 0 && esp_loader_get_target(&session->loader) != ESP8266_CHIP) {
        err = esp_loader_change_transmission_rate(&session->loader, after_baud);
        if (err != ESP_LOADER_SUCCESS && err != ESP_LOADER_ERROR_UNSUPPORTED_FUNC) {
            return err;
        }
    }

    return ESF_BRIDGE_OK;
}

int esf_session_reset(esf_session_t *session)
{
    if (session == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    esp_loader_reset_target(&session->loader);
    return ESF_BRIDGE_OK;
}

int esf_chip_info(esf_session_t *session, esf_chip_info_t *out)
{
    if (session == NULL || out == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(out, 0, sizeof(*out));
    out->target = (int)esp_loader_get_target(&session->loader);

    esp_loader_error_t err = esp_loader_read_mac(&session->loader, out->mac);
    if (err != ESP_LOADER_SUCCESS) {
        return err;
    }

    err = esp_loader_flash_detect_size(&session->loader, &out->flash_size);
    out->flash_size_ok = err == ESP_LOADER_SUCCESS;

    target_chip_t target = esp_loader_get_target(&session->loader);
    if (target != ESP8266_CHIP && target != ESP32_CHIP) {
        esp_loader_target_security_info_t security = {0};
        err = esp_loader_get_security_info(&session->loader, &security);
        if (err == ESP_LOADER_SUCCESS) {
            out->security_info_ok = true;
            out->secure_boot_enabled = security.secure_boot_enabled;
            out->secure_boot_aggressive_revoke_enabled = security.secure_boot_aggressive_revoke_enabled;
            out->secure_download_mode_enabled = security.secure_download_mode_enabled;
            out->flash_encryption_enabled = security.flash_encryption_enabled;
            out->jtag_software_disabled = security.jtag_software_disabled;
            out->jtag_hardware_disabled = security.jtag_hardware_disabled;
            out->usb_disabled = security.usb_disabled;
        }
    }

    return ESF_BRIDGE_OK;
}

int esf_flash_start(esf_session_t *session, uint32_t address, uint32_t image_size,
                    uint32_t block_size, bool skip_verify)
{
    if (session == NULL || image_size == 0 || block_size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(&session->flash_cfg, 0, sizeof(session->flash_cfg));
    session->flash_cfg.offset = address;
    session->flash_cfg.image_size = image_size;
    session->flash_cfg.block_size = block_size;
    session->flash_cfg.skip_verify = skip_verify;

    return esp_loader_flash_start(&session->loader, &session->flash_cfg);
}

int esf_flash_write(esf_session_t *session, const void *payload, uint32_t size)
{
    if (session == NULL || payload == NULL || size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_write(&session->loader, &session->flash_cfg, payload, size);
}

int esf_flash_finish(esf_session_t *session)
{
    if (session == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_finish(&session->loader, &session->flash_cfg);
}

int esf_flash_deflate_start(esf_session_t *session, uint32_t address, uint32_t image_size,
                            uint32_t compressed_size, uint32_t block_size)
{
    if (session == NULL || image_size == 0 || compressed_size == 0 || block_size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(&session->deflate_cfg, 0, sizeof(session->deflate_cfg));
    session->deflate_cfg.offset = address;
    session->deflate_cfg.image_size = image_size;
    session->deflate_cfg.compressed_size = compressed_size;
    session->deflate_cfg.block_size = block_size;

    return esp_loader_flash_deflate_start(&session->loader, &session->deflate_cfg);
}

int esf_flash_deflate_write(esf_session_t *session, void *payload, uint32_t size)
{
    if (session == NULL || payload == NULL || size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_deflate_write(&session->loader, &session->deflate_cfg, payload, size);
}

int esf_flash_deflate_finish(esf_session_t *session)
{
    if (session == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_deflate_finish(&session->loader, &session->deflate_cfg);
}

int esf_flash_verify_md5(esf_session_t *session, uint32_t address, uint32_t size,
                         const uint8_t *expected_md5)
{
    if (session == NULL || expected_md5 == NULL || size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_verify_known_md5(&session->loader, address, size, expected_md5);
}

int esf_flash_read(esf_session_t *session, uint8_t *buffer, uint32_t address, uint32_t size)
{
    if (session == NULL || buffer == NULL || size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_read(&session->loader, buffer, address, size);
}

int esf_flash_erase(esf_session_t *session)
{
    if (session == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_erase(&session->loader);
}

int esf_flash_erase_region(esf_session_t *session, uint32_t address, uint32_t size)
{
    if (session == NULL || size == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_flash_erase_region(&session->loader, address, size);
}

int esf_load_ram(esf_session_t *session, const uint8_t *image, uint32_t size)
{
    if (session == NULL || image == NULL || size < sizeof(esp_loader_bin_header_t)) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    const esp_loader_bin_header_t *header = (const esp_loader_bin_header_t *)image;
    uint32_t offset = esp_loader_get_target(&session->loader) == ESP8266_CHIP ? 0x8 : 0x18;
    if (size < offset) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    const uint8_t *cursor = image + offset;
    const uint8_t *end = image + size;
    esp_loader_mem_cfg_t mem_cfg = {0};

    for (uint32_t seg = 0; seg < header->segments; seg++) {
        if ((size_t)(end - cursor) < sizeof(uint32_t) * 2) {
            return ESF_BRIDGE_ERR_PARAM;
        }

        uint32_t address;
        uint32_t segment_size;
        memcpy(&address, cursor, sizeof(address));
        cursor += sizeof(address);
        memcpy(&segment_size, cursor, sizeof(segment_size));
        cursor += sizeof(segment_size);

        if ((uint32_t)(end - cursor) < segment_size) {
            return ESF_BRIDGE_ERR_PARAM;
        }

        mem_cfg = (esp_loader_mem_cfg_t){
            .offset = address,
            .size = segment_size,
            .block_size = ESF_RAM_BLOCK,
        };

        esp_loader_error_t err = esp_loader_mem_start(&session->loader, &mem_cfg);
        if (err != ESP_LOADER_SUCCESS) {
            return err;
        }

        uint32_t remaining = segment_size;
        const uint8_t *data = cursor;
        while (remaining > 0) {
            uint32_t chunk = remaining > ESF_RAM_BLOCK ? ESF_RAM_BLOCK : remaining;
            err = esp_loader_mem_write(&session->loader, &mem_cfg, data, chunk);
            if (err != ESP_LOADER_SUCCESS) {
                return err;
            }
            data += chunk;
            remaining -= chunk;
        }

        cursor += segment_size;
    }

    return esp_loader_mem_finish(&session->loader, &mem_cfg, header->entrypoint);
}

int esf_read_register(esf_session_t *session, uint32_t address, uint32_t *value)
{
    if (session == NULL || value == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_read_register(&session->loader, address, value);
}

int esf_write_register(esf_session_t *session, uint32_t address, uint32_t value)
{
    if (session == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    return esp_loader_write_register(&session->loader, address, value);
}
