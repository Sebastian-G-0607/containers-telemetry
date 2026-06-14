package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/rand"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
)

var ctx = context.Background()
var rdb *redis.Client
var totalRAMSent = false

func initValkey() {
	rdb = redis.NewClient(&redis.Options{
		Addr:     "localhost:6379",
		Password: "",
		DB:       0,
	})

	_, err := rdb.Ping(ctx).Result()
	if err != nil {
		log.Printf("[Valkey] Error al conectar: %v", err)
	} else {
		log.Println("[Valkey] Conectado exitosamente a Valkey")
	}
}

type MetricsPayload struct {
	Timestamp  int64                       `json:"timestamp"`
	Containers map[string]*ContainerStats `json:"containers"`
}

func cleanup() {
	log.Println("Realizando limpieza antes de salir...")
	removeCronJob()
}

func removeCronJob() {
	log.Println("Eliminando cronjob...")
	out, err := exec.Command("crontab", "-l").Output()
	if err != nil {
		// Si no hay crontab o hay error, no hacemos nada
		return
	}

	lines := strings.Split(string(out), "\n")
	var newLines []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if !strings.Contains(trimmed, "create-five-containers.sh") {
			newLines = append(newLines, trimmed)
		}
	}

	if len(newLines) == 0 {
		exec.Command("crontab", "-r").Run()
	} else {
		newCrontab := strings.Join(newLines, "\n") + "\n"
		cmd := exec.Command("crontab", "-")
		cmd.Stdin = strings.NewReader(newCrontab)
		cmd.Run()
	}
	log.Println("Cronjob de contenedores eliminado correctamente.")
}


type ContainerStats struct {
	Hash         string
	CPUUsage     float64
	MemoryUsage  float64
	RSS          float64
	VSZ          float64
	ProcessCount int
	Processes    []map[string]interface{}
}

type Thresholds struct {
	CPU float64
	RAM float64
	RSS float64
	VSZ float64
}

var ThresholdMap = map[string]Thresholds{
	"client": {
		CPU: 0.0388,
		RAM: 0.0660,
		RSS: 10584.0,
		VSZ: 1606276.0,
	},
	"sh+sleep2": {
		CPU: 0.1234,
		RAM: 0.0107,
		RSS: 1727.2,
		VSZ: 3288.0,
	},
	"sleep240": {
		CPU: 0.0345,
		RAM: 0.0056,
		RSS: 912.0,
		VSZ: 1636.0,
	},
}

type ContainerToDelete struct {
	Stats *ContainerStats
	Type  string
	Class string // "high" o "low"
	Score float64
}

func getContainerType(c *ContainerStats) string {
	if len(c.Processes) == 0 {
		return "unknown"
	}

	hasClient := false
	hasSleep240 := false
	hasShSleep2 := false

	for _, proc := range c.Processes {
		cmdline, _ := proc["Cmdline"].(string)
		cmdline = strings.TrimSpace(cmdline)

		if cmdline == "/client" {
			hasClient = true
		}
		if cmdline == "sleep 240" {
			hasSleep240 = true
		}
		if strings.HasPrefix(cmdline, "sh -c while true") || cmdline == "sleep 2" {
			hasShSleep2 = true
		}
	}

	if hasSleep240 {
		return "sleep240"
	}
	if hasClient {
		return "client"
	}
	if hasShSleep2 {
		return "sh+sleep2"
	}

	// Fallback to the first process cmdline
	if len(c.Processes) > 0 {
		firstCmd, _ := c.Processes[0]["Cmdline"].(string)
		firstCmd = strings.TrimSpace(firstCmd)
		if firstCmd == "/client" {
			return "client"
		}
		if firstCmd == "sleep 240" {
			return "sleep240"
		}
	}

	return "unknown"
}

func exceedsThreshold(c *ContainerStats, cType string) bool {
	t, ok := ThresholdMap[cType]
	if !ok {
		return false
	}
	return c.CPUUsage > t.CPU || c.MemoryUsage > t.RAM || c.RSS > t.RSS || c.VSZ > t.VSZ
}

func getWeightedScore(c *ContainerStats) float64 {
	return 0.40*c.MemoryUsage + 0.30*c.RSS + 0.20*c.CPUUsage + 0.10*c.VSZ
}

func main() {
	// Capturar señales de terminación para limpieza
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigs
		cleanup()
		os.Exit(0)
	}()

	// Ejecutar setenforce 0 al iniciar
	log.Println("Ejecutando setenforce 0...")
	if err := exec.Command("sudo", "setenforce", "0").Run(); err != nil {
		log.Printf("Aviso: No se pudo ejecutar setenforce 0: %v", err)
	}

	initValkey()

	// levantar servicios con docker compose
	log.Println("Iniciando servicios con Docker Compose...")

	cmd := exec.Command("docker", "compose", "up", "-d")

	cmd.Stdout = log.Writer()
	cmd.Stderr = log.Writer()

	if err := cmd.Run(); err != nil {
		log.Fatalf("Error crítico al iniciar Docker Compose: %v", err)
	}

	log.Println("Docker Compose ejecutado correctamente. Iniciando bucle principal...")

	time.Sleep(2 * time.Second)

	// crear el cronjob
	cronjobCmd := exec.Command("./cronjob-bin")
    cronjobCmd.Dir = "cronjob"
    log.Println("Ejecutando cronjob...")
    
    cronjobCmd.Stdout = log.Writer()
    cronjobCmd.Stderr = log.Writer()

    if err := cronjobCmd.Run(); err != nil {
        log.Fatalf("Error al ejecutar el cronjob: %v", err)
    }

	log.Println("Cronjob ejecutado correctamente. Iniciando bucle principal...")

	// instalar los módulos del kernel

	// primero compilar el módulo
	log.Println("Compilando módulo del kernel...")
	makeCmd := exec.Command("make")
	makeCmd.Dir = "kernel-module"

	if err := makeCmd.Run(); err != nil {
		log.Fatalf("Error al compilar el módulo del kernel: %v", err)
	}

	// eliminar el módulo del kernel si ya está instalado
	exec.Command("sudo", "rmmod", "system-processes").Run()

	// luego instalarlo y limpiar archivos de compilación
	log.Println("Instalando módulo del kernel...")
	insmodCmd := exec.Command("sudo", "insmod", "system-processes.ko")
	insmodCmd.Dir = "kernel-module"
	
	if err := insmodCmd.Run(); err != nil {
		log.Fatalf("Error al instalar el módulo del kernel: %v", err)
	}

	makeCleanCmd := exec.Command("make", "clean")
	makeCleanCmd.Dir = "kernel-module"

	if err := makeCleanCmd.Run(); err != nil {
		log.Printf("Error al limpiar archivos de compilación: %v", err)
	}

	// leer el archivo de proc y guardar la información en valkey
	for {
		// leer el archivo de proc y guardar la información en valkey
		processes, err := os.Open("/proc/continfo_pr1_so1_202300694")
		if err != nil {
			log.Fatalf("Error al abrir el archivo de /proc/continfo_pr1_so1_202300694: %v", err)
		}

		jsonData, err := io.ReadAll(processes)
		processes.Close()
		if err != nil {
			log.Fatalf("Error al leer el archivo de /proc/continfo_pr1_so1_202300694: %v", err)
		}

		var dictProcesses map[string]interface{}

		err = json.Unmarshal(jsonData, &dictProcesses)
		if err != nil {
			log.Fatalf("Error al parsear el JSON de /proc/continfo_pr1_so1_202300694: %v", err)
		}

		// Enviar Total RAM una sola vez y RAM usada/disponible en cada iteración
		timestamp := time.Now().Unix()
		totalRam, _ := dictProcesses["Totalram"].(float64)
		freeRam, _ := dictProcesses["Freeram"].(float64)
		usedRam, _ := dictProcesses["Usedram"].(float64)

		if !totalRAMSent && totalRam > 0 {
			err := rdb.Set(ctx, "ram:total", totalRam, 0).Err()
			if err != nil {
				log.Printf("[Valkey] Error al guardar ram:total: %v", err)
			} else {
				log.Printf("[Valkey] Total RAM guardado: %.0f KB", totalRam)
				totalRAMSent = true
			}
		}

		streamID := fmt.Sprintf("%d-0", timestamp*1000)

		err = rdb.XAdd(ctx, &redis.XAddArgs{
			Stream: "ram:used",
			ID:     streamID,
			Values: map[string]interface{}{"value": usedRam},
		}).Err()
		if err != nil {
			log.Printf("[Valkey] Error al guardar ram:used en Stream: %v", err)
		}

		err = rdb.XAdd(ctx, &redis.XAddArgs{
			Stream: "ram:free",
			ID:     streamID,
			Values: map[string]interface{}{"value": freeRam},
		}).Err()
		if err != nil {
			log.Printf("[Valkey] Error al guardar ram:free en Stream: %v", err)
		}

		groupedContainers := make(map[string]*ContainerStats)

		if processesList, ok := dictProcesses["Processes"].([]interface{}); ok {
			for _, item := range processesList {
				proc, ok := item.(map[string]interface{})
				if !ok {
					continue
				}

				isContainer, _ := proc["Container"].(bool)
				cgroup, _ := proc["Cgroup"].(string)

				if isContainer && strings.HasPrefix(cgroup, "/P1Containers.slice/docker-") {
					hashPart := strings.TrimPrefix(cgroup, "/P1Containers.slice/docker-")
					hash := strings.TrimSuffix(hashPart, ".scope")

					cpuUsage, _ := proc["CPU_Usage"].(float64)
					memUsage, _ := proc["Memory_Usage"].(float64)
					rss, _ := proc["rss"].(float64)
					vsz, _ := proc["vsz"].(float64)

					if _, exists := groupedContainers[hash]; !exists {
						groupedContainers[hash] = &ContainerStats{
							Hash: hash,
						}
					}
					groupedContainers[hash].CPUUsage += cpuUsage
					groupedContainers[hash].MemoryUsage += memUsage
					groupedContainers[hash].RSS += rss
					groupedContainers[hash].VSZ += vsz
					groupedContainers[hash].ProcessCount++
					groupedContainers[hash].Processes = append(groupedContainers[hash].Processes, proc)
				}
			}
		}

		containersJSON, err := json.MarshalIndent(groupedContainers, "", "  ")
		if err != nil {
			log.Printf("Error al formatear contenedores agrupados: %v", err)
		} else {
			log.Printf("Contenedores obtenidos:\n%s", string(containersJSON))
		}

		// Enviar todos los contenedores en ejecución con sus métricas de forma individualizada (usando XADD)
		// 1. Limpiar y refrescar el SET de contenedores activos en esta iteración y los rankings
		rdb.Del(ctx, "containers:active")
		rdb.Del(ctx, "ranking:cpu")
		rdb.Del(ctx, "ranking:ram")
		
		for hash, c := range groupedContainers {
			// Registrar hash en el SET de contenedores activos
			rdb.SAdd(ctx, "containers:active", hash)

			// Registrar tipo del contenedor
			cType := getContainerType(c)
			rdb.Set(ctx, fmt.Sprintf("container:%s:type", hash), cType, 1*time.Hour)

			// Registrar en rankings de CPU y RAM (PID:HASH)
			var pid float64
			if len(c.Processes) > 0 {
				pid, _ = c.Processes[0]["PID"].(float64)
			}
			rankingMember := fmt.Sprintf("%.0f:%s", pid, hash)

			rdb.ZAdd(ctx, "ranking:cpu", redis.Z{
				Score:  c.CPUUsage,
				Member: rankingMember,
			})
			rdb.ZAdd(ctx, "ranking:ram", redis.Z{
				Score:  c.MemoryUsage,
				Member: rankingMember,
			})

			// Registrar métricas en Streams individuales
			rdb.XAdd(ctx, &redis.XAddArgs{
				Stream: fmt.Sprintf("container:%s:cpu", hash),
				ID:     streamID,
				Values: map[string]interface{}{"value": c.CPUUsage},
			})

			rdb.XAdd(ctx, &redis.XAddArgs{
				Stream: fmt.Sprintf("container:%s:ram", hash),
				ID:     streamID,
				Values: map[string]interface{}{"value": c.MemoryUsage},
			})

			rdb.XAdd(ctx, &redis.XAddArgs{
				Stream: fmt.Sprintf("container:%s:rss", hash),
				ID:     streamID,
				Values: map[string]interface{}{"value": c.RSS},
			})

			rdb.XAdd(ctx, &redis.XAddArgs{
				Stream: fmt.Sprintf("container:%s:vsz", hash),
				ID:     streamID,
				Values: map[string]interface{}{"value": c.VSZ},
			})
		}

		// eliminar contenedores según el consumo
		var totalHigh, totalLow int
		var candidates []ContainerToDelete
		var deletedContainers []ContainerToDelete

		for _, c := range groupedContainers {
			cType := getContainerType(c)
			switch cType {
			case "client", "sh+sleep2":
				totalHigh++
				if exceedsThreshold(c, cType) {
					candidates = append(candidates, ContainerToDelete{
						Stats: c,
						Type:  cType,
						Class: "high",
						Score: getWeightedScore(c),
					})
				}
			case "sleep240":
				totalLow++
				if exceedsThreshold(c, cType) {
					candidates = append(candidates, ContainerToDelete{
						Stats: c,
						Type:  cType,
						Class: "low",
						Score: getWeightedScore(c),
					})
				}
			}
		}

		sort.Slice(candidates, func(i, j int) bool {
			return candidates[i].Score > candidates[j].Score
		})

		for _, cand := range candidates {
			if cand.Class == "high" {
				if totalHigh > 2 {
					log.Printf("[Daemon] Eliminando contenedor de alto consumo %s (%s) con promedio ponderado %.4f (CPU: %.4f, RAM: %.4f, RSS: %.4f, VSZ: %.4f)",
						cand.Stats.Hash, cand.Type, cand.Score, cand.Stats.CPUUsage, cand.Stats.MemoryUsage, cand.Stats.RSS, cand.Stats.VSZ)
					cmd := exec.Command("docker", "rm", "-f", cand.Stats.Hash)
					if err := cmd.Run(); err != nil {
						log.Printf("[Daemon] Error al eliminar contenedor %s: %v", cand.Stats.Hash, err)
					} else {
						log.Printf("[Daemon] Contenedor %s eliminado con éxito", cand.Stats.Hash)
						totalHigh--
						deletedContainers = append(deletedContainers, cand)
					}
				} else {
					log.Printf("[Daemon] Saltando eliminación del contenedor de alto consumo %s para mantener el mínimo de 2 en ejecución", cand.Stats.Hash)
				}
			} else if cand.Class == "low" {
				if totalLow > 3 {
					log.Printf("[Daemon] Eliminando contenedor de bajo consumo %s (%s) con promedio ponderado %.4f (CPU: %.4f, RAM: %.4f, RSS: %.4f, VSZ: %.4f)",
						cand.Stats.Hash, cand.Type, cand.Score, cand.Stats.CPUUsage, cand.Stats.MemoryUsage, cand.Stats.RSS, cand.Stats.VSZ)
					cmd := exec.Command("docker", "rm", "-f", cand.Stats.Hash)
					if err := cmd.Run(); err != nil {
						log.Printf("[Daemon] Error al eliminar contenedor %s: %v", cand.Stats.Hash, err)
					} else {
						log.Printf("[Daemon] Contenedor %s eliminado con éxito", cand.Stats.Hash)
						totalLow--
						deletedContainers = append(deletedContainers, cand)
					}
				} else {
					log.Printf("[Daemon] Saltando eliminación del contenedor de bajo consumo %s para mantener el mínimo de 3 en ejecución", cand.Stats.Hash)
				}
			}
		}

		// Enviar todos los contenedores eliminados en esta iteración con su información completa a un Stream
		for _, cand := range deletedContainers {
			rdb.XAdd(ctx, &redis.XAddArgs{
				Stream: "containers:deleted",
				ID:     "*", // Auto-generado para que tenga timestamp de milisegundos único
				Values: map[string]interface{}{
					"hash":  cand.Stats.Hash,
					"type":  cand.Type,
					"class": cand.Class,
					"score": cand.Score,
					"cpu":   cand.Stats.CPUUsage,
					"ram":   cand.Stats.MemoryUsage,
					"rss":   cand.Stats.RSS,
					"vsz":   cand.Stats.VSZ,
				},
			})
		}
		if len(deletedContainers) > 0 {
			log.Printf("[Valkey] %d contenedores eliminados registrados en Stream", len(deletedContainers))
		}

		randomNumber := 20 + rand.Intn(41)
		time.Sleep(time.Duration(randomNumber) * time.Second)
	}
}