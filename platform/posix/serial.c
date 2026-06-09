/*
 * SPDX-License-Identifier: Apache-2.0
 */

#include "serial.h"

#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/select.h>
#include <termios.h>
#include <unistd.h>

#ifdef __APPLE__
#include <IOKit/serial/ioss.h>
#endif

struct serial {
    int fd;
    unsigned baud;
};

static struct serial static_serial = {
    .fd = -1,
};
static bool static_serial_in_use;

struct baud_entry {
    unsigned baud;
    speed_t speed;
};

static const struct baud_entry baud_table[] = {
    {9600, B9600},
    {19200, B19200},
    {38400, B38400},
#ifdef B57600
    {57600, B57600},
#endif
#ifdef B115200
    {115200, B115200},
#endif
#ifdef B230400
    {230400, B230400},
#endif
#ifdef B460800
    {460800, B460800},
#endif
#ifdef B500000
    {500000, B500000},
#endif
#ifdef B576000
    {576000, B576000},
#endif
#ifdef B921600
    {921600, B921600},
#endif
#ifdef B1000000
    {1000000, B1000000},
#endif
#ifdef B1152000
    {1152000, B1152000},
#endif
#ifdef B1500000
    {1500000, B1500000},
#endif
#ifdef B2000000
    {2000000, B2000000},
#endif
#ifdef B2500000
    {2500000, B2500000},
#endif
#ifdef B3000000
    {3000000, B3000000},
#endif
#ifdef B3500000
    {3500000, B3500000},
#endif
#ifdef B4000000
    {4000000, B4000000},
#endif
    {0, 0},
};

static speed_t baud_lookup(unsigned baud)
{
    for (const struct baud_entry *e = baud_table; e->baud != 0; e++) {
        if (e->baud == baud) {
            return e->speed;
        }
    }
    return 0;
}

int serial_open(struct serial **out, const char *path)
{
    if (out == NULL || path == NULL) {
        return -EINVAL;
    }
    *out = NULL;

    int fd = open(path, O_RDWR | O_NOCTTY);
    if (fd < 0) {
        return -errno;
    }

    if (fcntl(fd, F_SETFD, FD_CLOEXEC) < 0) {
        int err = errno;
        close(fd);
        return -err;
    }

    struct termios tio;
    if (tcgetattr(fd, &tio) < 0) {
        int err = errno;
        close(fd);
        return -err;
    }

    cfmakeraw(&tio);
    tio.c_cflag |= CLOCAL | CREAD;
    tio.c_cflag &= (tcflag_t)~(PARENB | CSTOPB | CSIZE);
    tio.c_cflag |= CS8;
#ifdef CRTSCTS
    tio.c_cflag &= (tcflag_t)~CRTSCTS;
#endif
    tio.c_iflag &= (tcflag_t)~(IXON | IXOFF | IXANY);
    tio.c_cc[VMIN] = 0;
    tio.c_cc[VTIME] = 0;

    if (tcsetattr(fd, TCSANOW, &tio) < 0) {
        int err = errno;
        close(fd);
        return -err;
    }

    if (static_serial_in_use) {
        close(fd);
        return -EBUSY;
    }

    static_serial.fd = fd;
    static_serial.baud = 0;
    static_serial_in_use = true;
    *out = &static_serial;
    return 0;
}

void serial_close(struct serial *s)
{
    if (s == NULL) {
        return;
    }
    if (s->fd >= 0) {
        close(s->fd);
    }
    s->fd = -1;
    s->baud = 0;
    if (s == &static_serial) {
        static_serial_in_use = false;
    }
}

int serial_set_baud(struct serial *s, unsigned baud)
{
    if (s == NULL || baud == 0) {
        return -EINVAL;
    }

    speed_t speed = baud_lookup(baud);
    if (speed != 0) {
        struct termios tio;
        if (tcgetattr(s->fd, &tio) < 0) {
            return -errno;
        }
        if (cfsetispeed(&tio, speed) < 0 || cfsetospeed(&tio, speed) < 0) {
            return -errno;
        }
        if (tcsetattr(s->fd, TCSANOW, &tio) < 0) {
            return -errno;
        }
    } else {
#ifdef __APPLE__
        speed_t arbitrary = (speed_t)baud;
        if (ioctl(s->fd, IOSSIOSPEED, &arbitrary) < 0) {
            return -errno;
        }
#else
        return -EINVAL;
#endif
    }

    s->baud = baud;
    return 0;
}

ssize_t serial_read(struct serial *s, void *buf, size_t n, unsigned timeout_ms)
{
    if (s == NULL || buf == NULL || n == 0) {
        errno = EINVAL;
        return -1;
    }

    fd_set rfds;
    FD_ZERO(&rfds);
    FD_SET(s->fd, &rfds);

    struct timeval tv = {
        .tv_sec = (long)(timeout_ms / 1000U),
        .tv_usec = (long)((timeout_ms % 1000U) * 1000U),
    };

    int rc;
    do {
        rc = select(s->fd + 1, &rfds, NULL, NULL, &tv);
    } while (rc < 0 && errno == EINTR);

    if (rc < 0) {
        return -1;
    }
    if (rc == 0) {
        return 0;
    }

    return read(s->fd, buf, n);
}

ssize_t serial_write(struct serial *s, const void *buf, size_t n)
{
    if (s == NULL || buf == NULL) {
        errno = EINVAL;
        return -1;
    }

    const uint8_t *p = (const uint8_t *)buf;
    size_t written_total = 0;
    while (written_total < n) {
        ssize_t written = write(s->fd, p + written_total, n - written_total);
        if (written < 0) {
            if (errno == EINTR) {
                continue;
            }
            return -1;
        }
        written_total += (size_t)written;
    }
    return (ssize_t)written_total;
}

static int set_modem_bit(int fd, int bit, int on)
{
    int bits = bit;
    if (ioctl(fd, on ? TIOCMBIS : TIOCMBIC, &bits) < 0) {
        return -errno;
    }
    return 0;
}

int serial_set_dtr(struct serial *s, int on)
{
    return set_modem_bit(s->fd, TIOCM_DTR, on);
}

int serial_set_rts(struct serial *s, int on)
{
    return set_modem_bit(s->fd, TIOCM_RTS, on);
}

int serial_set_dtr_rts(struct serial *s, int dtr, int rts)
{
    int bits;
    if (ioctl(s->fd, TIOCMGET, &bits) < 0) {
        return -errno;
    }

    if (dtr) {
        bits |= TIOCM_DTR;
    } else {
        bits &= ~TIOCM_DTR;
    }

    if (rts) {
        bits |= TIOCM_RTS;
    } else {
        bits &= ~TIOCM_RTS;
    }

    if (ioctl(s->fd, TIOCMSET, &bits) < 0) {
        return -errno;
    }
    return 0;
}

int serial_flush_input(struct serial *s)
{
    if (tcflush(s->fd, TCIFLUSH) < 0) {
        return -errno;
    }
    return 0;
}

int serial_get_usb_id(const char *device, unsigned int *vid, unsigned int *pid)
{
#ifdef __linux__
    const char *name = strrchr(device, '/');
    name = name ? name + 1 : device;

    char vid_path[256];
    char pid_path[256];
    snprintf(vid_path, sizeof(vid_path), "/sys/class/tty/%s/device/../idVendor", name);
    snprintf(pid_path, sizeof(pid_path), "/sys/class/tty/%s/device/../idProduct", name);

    FILE *f = fopen(vid_path, "r");
    if (f == NULL) {
        return -1;
    }
    if (fscanf(f, "%x", vid) != 1) {
        fclose(f);
        return -1;
    }
    fclose(f);

    f = fopen(pid_path, "r");
    if (f == NULL) {
        return -1;
    }
    if (fscanf(f, "%x", pid) != 1) {
        fclose(f);
        return -1;
    }
    fclose(f);
    return 0;
#else
    (void)device;
    (void)vid;
    (void)pid;
    return -1;
#endif
}
