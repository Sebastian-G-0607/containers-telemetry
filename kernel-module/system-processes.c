#include <linux/module.h>
#include <linux/kernel.h>
#include <linux/string.h>
#include <linux/init.h>
#include <linux/proc_fs.h>
#include <linux/seq_file.h>
#include <linux/mm.h>
#include <linux/sched.h>
#include <linux/timer.h>
#include <linux/jiffies.h>
#include <linux/uaccess.h>
#include <linux/tty.h>
#include <linux/sched/signal.h>
#include <linux/fs.h>
#include <linux/slab.h>
#include <linux/sched/mm.h>
#include <linux/binfmts.h>
#include <linux/timekeeping.h>
#include <linux/pid_namespace.h>
#include <linux/nsproxy.h>
#include <linux/cgroup.h>
#include <linux/vmstat.h>

MODULE_LICENSE("GPL");
MODULE_AUTHOR("Eduardo Gutierrez");
MODULE_DESCRIPTION("Modulo para leer informacion de memoria y CPU en JSON");
MODULE_VERSION("1.0");

#define SYS_INFO_PROC_NAME "continfo_pr1_so1_202300694"
#define MAX_LENGTH_CMDLINE 512

static char *fetch_task_cmdline(struct task_struct *p_task)
{
    struct mm_struct *m_desc;
    char *cmd_buf;
    unsigned long arg_begin = 0, arg_finish = 0;
    int str_len = 0, idx;

    cmd_buf = kmalloc(MAX_LENGTH_CMDLINE, GFP_KERNEL);
    if (!cmd_buf)
        return NULL;

    m_desc = get_task_mm(p_task);
    if (!m_desc) {
        kfree(cmd_buf);
        return NULL;
    }

    down_read(&m_desc->mmap_lock);
    arg_begin = m_desc->arg_start;
    arg_finish = m_desc->arg_end;
    up_read(&m_desc->mmap_lock);

    if (arg_finish > arg_begin)
        str_len = arg_finish - arg_begin;
    else
        str_len = 0;

    if (str_len > MAX_LENGTH_CMDLINE - 1)
        str_len = MAX_LENGTH_CMDLINE - 1;

    if (str_len > 0) {
        if (access_process_vm(p_task, arg_begin, cmd_buf, str_len, 0) != str_len) {
            mmput(m_desc);
            kfree(cmd_buf);
            return NULL;
        }
    } else {
        cmd_buf[0] = '\0';
    }

    cmd_buf[str_len] = '\0';

    for (idx = 0; idx < str_len; idx++)
        if (cmd_buf[idx] == '\0')
            cmd_buf[idx] = ' ';

    while (str_len > 0 && cmd_buf[str_len - 1] == ' ')
        cmd_buf[--str_len] = '\0';

    mmput(m_desc);
    return cmd_buf;
}

static void seq_print_json_string(struct seq_file *seq_out, const char *str) {
    while (*str) {
        unsigned char c = (unsigned char)*str;
        if (c == '"')       seq_printf(seq_out, "\\\"");
        else if (c == '\\') seq_printf(seq_out, "\\\\");
        else if (c == '\n') seq_printf(seq_out, "\\n");
        else if (c == '\r') seq_printf(seq_out, "\\r");
        else if (c == '\t') seq_printf(seq_out, "\\t");
        else if (c < 0x20 || c > 0x7E) seq_printf(seq_out, "\\u%04x", c);
        else seq_printf(seq_out, "%c", c);
        str++;
    }
}

static int render_sysinfo(struct seq_file *seq_out, void *data_ptr) {
    struct sysinfo mem_info;
    struct task_struct *tsk;
    unsigned long total_ticks;
    int first_flag = 1;
    int cnt_procs = 0;

    si_meminfo(&mem_info);
    total_ticks = jiffies;

    unsigned long total_kb     = mem_info.totalram << (PAGE_SHIFT - 10);
    unsigned long free_kb      = mem_info.freeram  << (PAGE_SHIFT - 10);
    unsigned long cached_kb    = global_node_page_state(NR_FILE_PAGES) << (PAGE_SHIFT - 10);
    unsigned long slab_reclaim_kb = global_node_page_state(NR_SLAB_RECLAIMABLE_B) >> 10;
    unsigned long buffers_kb   = mem_info.bufferram << (PAGE_SHIFT - 10);

    unsigned long available_kb = free_kb + cached_kb + slab_reclaim_kb - buffers_kb;
    if (available_kb > total_kb)
        available_kb = total_kb;

    unsigned long used_kb = total_kb - available_kb;

    seq_printf(seq_out, "{\n");
    seq_printf(seq_out, "  \"Totalram\": %lu,\n", total_kb);
    seq_printf(seq_out, "  \"Freeram\": %lu,\n", free_kb);
    seq_printf(seq_out, "  \"Usedram\": %lu,\n", used_kb);

    for_each_process(tsk) {
        cnt_procs++;
    }

    seq_printf(seq_out, "  \"Procs\": %d,\n", cnt_procs);
    seq_printf(seq_out, "  \"Processes\": [\n");

    for_each_process(tsk) {
        unsigned long v_size = 0;
        unsigned long r_size = 0;
        unsigned long pct_mem = 0;
        unsigned long pct_cpu = 0;
        unsigned long time_total = 0;
        char *cmd_path = NULL;

        if (tsk->mm) {
            v_size = tsk->mm->total_vm << (PAGE_SHIFT - 10);
            r_size = get_mm_rss(tsk->mm) << (PAGE_SHIFT - 10);

            if (total_kb > 0)
                pct_mem = (r_size * 1000000) / total_kb;
        }

        time_total = tsk->utime + tsk->stime;
        if (total_ticks > 0) {
            pct_cpu = (time_total * 1000000) / total_ticks;
            pct_cpu = pct_cpu / num_online_cpus();
        }

        cmd_path = fetch_task_cmdline(tsk);

        if (!first_flag) {
            seq_printf(seq_out, ",\n");
        } else {
            first_flag = 0;
        }

        bool in_container = false;
        struct pid_namespace *ns = task_active_pid_ns(tsk);
        if (ns)
            in_container = ns->level > 0;

        char cg_path[256] = "N/A";
        rcu_read_lock();
        if (tsk->cgroups) {
            cgroup_path(tsk->cgroups->dfl_cgrp, cg_path, sizeof(cg_path));
        }
        rcu_read_unlock();

        seq_printf(seq_out, "    {\n");
        seq_printf(seq_out, "      \"PID\": %d,\n", tsk->pid);
        seq_printf(seq_out, "      \"Name\": \"%s\",\n", tsk->comm);

        seq_printf(seq_out, "      \"Cmdline\": \"");
        seq_print_json_string(seq_out, cmd_path ? cmd_path : "N/A");
        seq_printf(seq_out, "\",\n");

        seq_printf(seq_out, "      \"vsz\": %lu,\n", v_size);
        seq_printf(seq_out, "      \"rss\": %lu,\n", r_size);
        seq_printf(seq_out, "      \"Memory_Usage\": %lu.%04lu,\n", pct_mem / 10000, pct_mem % 10000);
        seq_printf(seq_out, "      \"CPU_Usage\": %lu.%04lu,\n", pct_cpu / 10000, pct_cpu % 10000);
        seq_printf(seq_out, "      \"Container\": %s,\n", in_container ? "true" : "false");

        seq_printf(seq_out, "      \"Cgroup\": \"");
        seq_print_json_string(seq_out, cg_path);
        seq_printf(seq_out, "\"\n");

        seq_printf(seq_out, "    }");

        if (cmd_path)
            kfree(cmd_path);
    }

    seq_printf(seq_out, "\n  ]\n}\n");
    return 0;
}

static int open_system_info(struct inode *ino, struct file *fil) {
    return single_open(fil, render_sysinfo, NULL);
}

static const struct proc_ops system_info_ops = {
    .proc_open    = open_system_info,
    .proc_read    = seq_read,
    .proc_lseek   = seq_lseek,
    .proc_release = single_release,
};

static int __init init_system_info(void) {
    proc_create(SYS_INFO_PROC_NAME, 0, NULL, &system_info_ops);
    printk(KERN_INFO "continfo_pr1_so1_202300694: modulo cargado\n");
    return 0;
}

static void __exit exit_system_info(void) {
    remove_proc_entry(SYS_INFO_PROC_NAME, NULL);
    printk(KERN_INFO "continfo_pr1_so1_202300694: modulo descargado\n");
}

module_init(init_system_info);
module_exit(exit_system_info);