package main

import (
	"encoding/json"
	"io"
	"log"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"time"
)

type ContainerStats struct {
	Hash         string
	CPUUsage     float64
	MemoryUsage  float64
	RSS          float64
	VSZ          float64
	ProcessCount int
	Processes    []map[string]interface{}
}

func main() {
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
		// leer el archivo de /proc/system-processes
		processes, err := os.Open("/proc/system-processes")
		if err != nil {
			log.Fatalf("Error al abrir el archivo de /proc/system-processes: %v", err)
		}
		defer processes.Close()

		jsonData, err := io.ReadAll(processes)
		if err != nil {
			log.Fatalf("Error al leer el archivo de /proc/system-processes: %v", err)
		}

		var dictProcesses map[string]interface{}

		err = json.Unmarshal(jsonData, &dictProcesses)
		if err != nil {
			log.Fatalf("Error al parsear el JSON de /proc/system-processes: %v", err)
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

		randomNumber := 20 + rand.Intn(41)
		time.Sleep(time.Duration(randomNumber) * time.Second)
	}
}