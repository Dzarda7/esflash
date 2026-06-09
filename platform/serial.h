/*
 * SPDX-License-Identifier: Apache-2.0
 */

#pragma once

#include <stddef.h>
#include <stdint.h>
#include <sys/types.h>

struct serial;

int serial_open(struct serial **out, const char *path);
void serial_close(struct serial *s);
int serial_set_baud(struct serial *s, unsigned baud);
ssize_t serial_read(struct serial *s, void *buf, size_t n, unsigned timeout_ms);
ssize_t serial_write(struct serial *s, const void *buf, size_t n);
int serial_set_dtr(struct serial *s, int on);
int serial_set_rts(struct serial *s, int on);
int serial_set_dtr_rts(struct serial *s, int dtr, int rts);
int serial_flush_input(struct serial *s);
int serial_get_usb_id(const char *device, unsigned int *vid, unsigned int *pid);
