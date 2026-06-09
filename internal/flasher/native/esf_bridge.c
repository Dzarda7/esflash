#include "esf_bridge.h"

#include <string.h>

#include "esflash_port.h"
#include "go_port.h"
#include "protocol.h"

#define ESF_DEVICE_PATH_MAX 1024

static esp_loader_t s_loader;
static esflash_port_t s_port;
static char s_device[ESF_DEVICE_PATH_MAX];
static bool s_initialized;
static esf_go_port_t s_go_port;

int esf_loader_init(const char *device, uint32_t baud, int reset_mode)
{
    if (device == NULL || baud == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    if (s_initialized) {
        esp_loader_deinit(&s_loader);
        s_initialized = false;
    }

    esflash_reset_mode_t mode = ESFLASH_RESET_DTR_RTS;
    if (reset_mode == 1) {
        mode = ESFLASH_RESET_NONE;
    } else if (reset_mode != 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(&s_loader, 0, sizeof(s_loader));
    memset(&s_port, 0, sizeof(s_port));
    size_t len = strnlen(device, sizeof(s_device));
    if (len == sizeof(s_device)) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    memcpy(s_device, device, len + 1);
    s_port.port.ops = esflash_port_ops_get();
    s_port.device = s_device;
    s_port.baudrate = baud;
    s_port.reset_mode = mode;

    esp_loader_error_t err = esp_loader_init_serial(&s_loader, &s_port.port);
    if (err != ESP_LOADER_SUCCESS) {
        return err;
    }
    s_initialized = true;
    return ESF_BRIDGE_OK;
}

int esf_loader_init_go(uintptr_t handle, uint32_t baud, int reset_mode)
{
    if (handle == 0 || baud == 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    if (s_initialized) {
        esp_loader_deinit(&s_loader);
        s_initialized = false;
    }

    esflash_reset_mode_t mode = ESFLASH_RESET_DTR_RTS;
    if (reset_mode == 1) {
        mode = ESFLASH_RESET_NONE;
    } else if (reset_mode != 0) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(&s_loader, 0, sizeof(s_loader));
    memset(&s_port, 0, sizeof(s_port));
    memset(s_device, 0, sizeof(s_device));
    memset(&s_go_port, 0, sizeof(s_go_port));
    esf_go_port_init(&s_go_port, handle, baud, mode);

    esp_loader_error_t err = esp_loader_init_serial(&s_loader, &s_go_port.port);
    if (err != ESP_LOADER_SUCCESS) {
        memset(&s_go_port, 0, sizeof(s_go_port));
        return err;
    }
    s_initialized = true;
    return ESF_BRIDGE_OK;
}

void esf_loader_deinit(void)
{
    if (!s_initialized) {
        return;
    }
    esp_loader_deinit(&s_loader);
    s_initialized = false;
    memset(&s_loader, 0, sizeof(s_loader));
    memset(&s_port, 0, sizeof(s_port));
    memset(&s_go_port, 0, sizeof(s_go_port));
    memset(s_device, 0, sizeof(s_device));
}

esp_loader_t *esf_loader(void)
{
    return &s_loader;
}

int esf_flash_deflate_finish_with_timeout(esp_loader_t *loader, uint32_t timeout_ms)
{
    if (loader == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }
    if (loader->_protocol_type == ESP_LOADER_PROTOCOL_SPI) {
        return ESP_LOADER_ERROR_UNSUPPORTED_FUNC;
    }
    if (!loader->_stub_running) {
        return ESP_LOADER_SUCCESS;
    }
    loader->_port->ops->start_timer(loader->_port, timeout_ms);
    return loader_flash_deflate_end_cmd(loader, true);
}

int esf_chip_info(esp_loader_t *loader, esf_chip_info_t *out)
{
    if (loader == NULL || out == NULL) {
        return ESF_BRIDGE_ERR_PARAM;
    }

    memset(out, 0, sizeof(*out));
    out->target = (int)esp_loader_get_target(loader);

    esp_loader_error_t err = esp_loader_read_mac(loader, out->mac);
    if (err != ESP_LOADER_SUCCESS) {
        return err;
    }

    err = esp_loader_flash_detect_size(loader, &out->flash_size);
    out->flash_size_ok = err == ESP_LOADER_SUCCESS;

    target_chip_t target = esp_loader_get_target(loader);
    if (target != ESP8266_CHIP && target != ESP32_CHIP) {
        esp_loader_target_security_info_t security = {0};
        err = esp_loader_get_security_info(loader, &security);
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

